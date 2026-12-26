package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthenticationMiddleware(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	issuer := "ISSUER_PLACEHOLDER"
	var discoveryServer *httptest.Server
	discoveryServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":   issuer,
				"jwks_uri": discoveryServer.URL + "/keys",
			})
		case "/keys":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]string{{
					"kty": "RSA",
					"alg": "RS256",
					"use": "sig",
					"kid": "test-key",
					"n":   base64.RawURLEncoding.EncodeToString(privateKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privateKey.E)).Bytes()),
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer discoveryServer.Close()
	issuer = discoveryServer.URL

	middleware := NewAuthenticationMiddleware("photos", issuer)
	nextCalls := 0
	handler := middleware.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalls++
		w.WriteHeader(http.StatusNoContent)
	}))

	tests := []struct {
		name      string
		authValue string
		wantCode  int
	}{
		{name: "missing header", wantCode: http.StatusForbidden},
		{name: "wrong scheme", authValue: "Basic abc", wantCode: http.StatusForbidden},
		{name: "malformed bearer token", authValue: "Bearer a.b", wantCode: http.StatusForbidden},
		{name: "invalid signature", authValue: "Bearer " + signTestJWT(t, privateKey, issuer, true) + "x", wantCode: http.StatusForbidden},
		{name: "valid token", authValue: "Bearer " + signTestJWT(t, privateKey, issuer, false), wantCode: http.StatusNoContent},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			if test.authValue != "" {
				request.Header.Set("Authorization", test.authValue)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode {
				t.Fatalf("status = %d, want %d; body %q", response.Code, test.wantCode, response.Body)
			}
		})
	}
	if nextCalls != 1 {
		t.Fatalf("next handler called %d times, want exactly once", nextCalls)
	}
}

func signTestJWT(t *testing.T, key *rsa.PrivateKey, issuer string, expired bool) string {
	t.Helper()
	header, err := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key", "typ": "JWT"})
	if err != nil {
		t.Fatalf("marshal JWT header: %v", err)
	}
	expiration := time.Now().Add(time.Hour)
	if expired {
		expiration = time.Now().Add(-time.Hour)
	}
	claims, err := json.Marshal(map[string]any{
		"iss": issuer,
		"sub": "test-subject",
		"aud": []string{"photos"},
		"iat": time.Now().Unix(),
		"exp": expiration.Unix(),
	})
	if err != nil {
		t.Fatalf("marshal JWT claims: %v", err)
	}

	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign JWT: %v", err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestAuthenticationMiddlewareRejectsExpiredToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "openid-configuration") {
			_ = json.NewEncoder(w).Encode(map[string]string{"issuer": server.URL, "jwks_uri": server.URL + "/keys"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA",
			"alg": "RS256",
			"use": "sig",
			"kid": "test-key",
			"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	defer server.Close()

	handler := NewAuthenticationMiddleware("photos", server.URL).Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("next handler called for an expired token")
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer "+signTestJWT(t, key, server.URL, true))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expired-token status = %d, want %d", response.Code, http.StatusForbidden)
	}
}
