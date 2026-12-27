package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSpaHandlerServesStaticAsset(t *testing.T) {
	staticDir := t.TempDir()
	assetDir := filepath.Join(staticDir, "assets")
	if err := os.Mkdir(assetDir, 0o755); err != nil {
		t.Fatalf("create assets directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "app.js"), []byte("asset contents"), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}

	handler := newSpaHandler(staticDir)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))

	if response.Code != http.StatusOK || response.Body.String() != "asset contents" {
		t.Fatalf("asset response = %d %q", response.Code, response.Body.String())
	}
	if got, want := response.Header().Get("Cache-Control"), "max-age=31556736, immutable"; got != want {
		t.Fatalf("asset Cache-Control = %q, want %q", got, want)
	}
}

func TestSpaHandlerFallsBackToIndex(t *testing.T) {
	staticDir := t.TempDir()
	index := []byte("<main>app shell</main>")
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), index, 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}

	handler := newSpaHandler(staticDir)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/photos/unknown", nil))

	if response.Code != http.StatusOK || response.Body.String() != string(index) {
		t.Fatalf("fallback response = %d %q", response.Code, response.Body.String())
	}
	if got, want := response.Header().Get("Cache-Control"), "max-age=86400"; got != want {
		t.Fatalf("fallback Cache-Control = %q, want %q", got, want)
	}
}

func TestSpaHandlerServesNonAssetAndFallsBackForDirectory(t *testing.T) {
	staticDir := t.TempDir()
	index := []byte("<main>index</main>")
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), index, 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "app.js"), []byte("app code"), 0o644); err != nil {
		t.Fatalf("write app file: %v", err)
	}
	if err := os.Mkdir(filepath.Join(staticDir, "nested"), 0o755); err != nil {
		t.Fatalf("create nested directory: %v", err)
	}

	handler := newSpaHandler(staticDir)
	fileResponse := httptest.NewRecorder()
	handler.ServeHTTP(fileResponse, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if fileResponse.Code != http.StatusOK || fileResponse.Body.String() != "app code" {
		t.Fatalf("non-asset file response = %d %q", fileResponse.Code, fileResponse.Body.String())
	}
	if got, want := fileResponse.Header().Get("Cache-Control"), "max-age=86400"; got != want {
		t.Fatalf("non-asset Cache-Control = %q, want %q", got, want)
	}

	directoryResponse := httptest.NewRecorder()
	handler.ServeHTTP(directoryResponse, httptest.NewRequest(http.MethodGet, "/nested/", nil))
	if directoryResponse.Code != http.StatusOK || directoryResponse.Body.String() != string(index) {
		t.Fatalf("directory fallback = %d %q", directoryResponse.Code, directoryResponse.Body.String())
	}

	invalidPathRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	invalidPathRequest.URL.Path = "/\x00"
	invalidPathResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidPathResponse, invalidPathRequest)
	if invalidPathResponse.Code != http.StatusInternalServerError {
		t.Fatalf("invalid filesystem path status = %d, want %d", invalidPathResponse.Code, http.StatusInternalServerError)
	}
}

func TestSpaHandlerDoesNotServeThroughSymlinkOutsideStaticDir(t *testing.T) {
	staticDir := t.TempDir()
	outsideDir := t.TempDir()
	secret := []byte("outside static directory")
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), secret, 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(staticDir, "escape")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	handler := newSpaHandler(staticDir)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/escape/secret.txt", nil))

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("symlink escape status = %d, want %d", response.Code, http.StatusInternalServerError)
	}
	if response.Body.String() == string(secret) {
		t.Fatal("served a file outside the static directory")
	}
}
