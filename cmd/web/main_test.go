package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"
)

type mainCollectionsServer struct {
	pb.UnimplementedCollectionsServer
}

func (mainCollectionsServer) Get(_ context.Context, _ *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
	return &pb.GetCollectionInfoResponse{Result: &pb.CollectionInfo{}}, nil
}

func TestMainLifecycle(t *testing.T) {
	for _, address := range []string{":8080", ":8081"} {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			t.Skipf("server port %s is unavailable: %v", address, err)
		}
		_ = listener.Close()
	}

	qdrantListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for Qdrant: %v", err)
	}
	qdrantServer := grpc.NewServer()
	pb.RegisterCollectionsServer(qdrantServer, mainCollectionsServer{})
	go func() {
		_ = qdrantServer.Serve(qdrantListener)
	}()
	defer qdrantServer.Stop()

	var issuer *httptest.Server
	issuer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":   issuer.URL,
			"jwks_uri": issuer.URL + "/keys",
		})
	}))
	defer issuer.Close()

	configPath := filepath.Join(t.TempDir(), "oauth.yaml")
	config := "clientId: test-client\nauthority: " + issuer.URL + "\nscopes:\n  - photos.read\naudience: photos-api\nissuer: " + issuer.URL + "\n"
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatalf("write OAuth settings: %v", err)
	}
	spaDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(spaDir, "index.html"), []byte("test SPA"), 0o600); err != nil {
		t.Fatalf("write SPA index: %v", err)
	}

	oldArgs := os.Args
	os.Args = []string{
		"web",
		"-qdrant-addr=" + qdrantListener.Addr().String(),
		"-oauth-config=" + configPath,
		"-spa-dir=" + spaDir,
	}
	defer func() { os.Args = oldArgs }()

	readiness := make(chan bool, 1)
	go func() {
		deadline := time.Now().Add(10 * time.Second)
		ready := false
		for time.Now().Before(deadline) {
			publicReady := getStatus("http://127.0.0.1:8080/") == http.StatusOK
			internalReady := getStatus("http://127.0.0.1:8081/_health/internal") == http.StatusOK
			if publicReady && internalReady {
				ready = true
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		readiness <- ready
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()

	main()

	if !<-readiness {
		t.Fatal("public/internal servers did not become ready before shutdown")
	}
}

func TestServeHTTPClosedServer(t *testing.T) {
	srv := &http.Server{Addr: "127.0.0.1:0"}
	if err := srv.Close(); err != nil {
		t.Fatalf("close server: %v", err)
	}
	serveHTTP(srv)
}

func getStatus(url string) int {
	client := http.Client{Timeout: 100 * time.Millisecond}
	response, err := client.Get(url)
	if err != nil {
		return 0
	}
	defer response.Body.Close()
	return response.StatusCode
}
