package server

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	pb "github.com/qdrant/go-client/qdrant"
	"github.com/rokeller/photo-search/internal/web/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAuthConfigHandler(t *testing.T) {
	ctx := publicServerContext{serverContext: &serverContext{
		oauthSettings: models.OAuthSettings{
			ClientId:  "browser-id",
			Authority: "https://login.example/",
			Scopes:    []string{"photos.read", "photos.write"},
		},
	}}
	router := mux.NewRouter()
	ctx.addAuthConfig(router.PathPrefix("/.auth").Subrouter())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/.auth/config.js", nil))

	if response.Code != http.StatusOK ||
		response.Header().Get("Content-Type") != "application/javascript; charset=utf-8" ||
		response.Header().Get("Cache-Control") != "max-age=172800" {
		t.Fatalf("auth config response = %d headers %v", response.Code, response.Header())
	}
	for _, fragment := range []string{
		`ps.auth.clientId="browser-id";`,
		`ps.auth.authority="https://login.example/";`,
		`ps.auth.scopes=["photos.read" "photos.write"];`,
		"globalThis.photoSearch=ps;",
	} {
		if !strings.Contains(response.Body.String(), fragment) {
			t.Errorf("auth config %q missing %q", response.Body.String(), fragment)
		}
	}
}

func TestNewPublicServerRoutes(t *testing.T) {
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("spa shell"), 0o600); err != nil {
		t.Fatalf("write SPA index: %v", err)
	}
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

	serverCtx := &serverContext{
		spaRootDir: staticDir,
		oauthSettings: models.OAuthSettings{
			ClientId:  "client",
			Authority: issuer.URL,
			Scopes:    []string{"photos.read"},
			Issuer:    issuer.URL,
		},
	}
	srv := NewPublicServer(serverCtx)
	if srv.Addr != ":8080" {
		t.Fatalf("public server address = %q, want :8080", srv.Addr)
	}

	authConfig := httptest.NewRecorder()
	srv.Handler.ServeHTTP(authConfig, httptest.NewRequest(http.MethodGet, "/.auth/config.js", nil))
	if authConfig.Code != http.StatusOK {
		t.Fatalf("auth config status = %d", authConfig.Code)
	}

	api := httptest.NewRecorder()
	apiRequest := httptest.NewRequest(http.MethodPost, "/api/v1/photos/search", strings.NewReader(`{"query":"snow"}`))
	apiRequest.Header.Set("Content-Type", "application/json")
	srv.Handler.ServeHTTP(api, apiRequest)
	if api.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated API status = %d, want %d", api.Code, http.StatusForbidden)
	}

	spa := httptest.NewRecorder()
	srv.Handler.ServeHTTP(spa, httptest.NewRequest(http.MethodGet, "/", nil))
	if spa.Code != http.StatusOK || spa.Body.String() != "spa shell" {
		t.Fatalf("SPA route response = %d %q", spa.Code, spa.Body.String())
	}
}

func TestSearchAndRecommendHandlers(t *testing.T) {
	embeddingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"v":[0.1,0.2]}`))
	}))
	defer embeddingServer.Close()

	queryCount := 0
	points := &pointsTestServer{
		query: func(_ context.Context, req *pb.QueryPoints) (*pb.QueryResponse, error) {
			queryCount++
			if req.GetLimit() != 4 || req.GetOffset() != 2 {
				t.Errorf("query limit/offset = %d/%d", req.GetLimit(), req.GetOffset())
			}
			return &pb.QueryResponse{Result: []*pb.ScoredPoint{{
				Id:      pb.NewID("photo-id"),
				Payload: payloadWithPath("/photo.jpg"),
			}}}, nil
		},
	}
	serverCtx := startQdrantTestServer(t, points, &collectionsTestServer{})
	serverCtx.embeddingsServiceBaseUrl = embeddingServer.URL
	ctx := publicServerContext{serverContext: serverCtx}

	searchRequest := httptest.NewRequest(http.MethodPost, "/search",
		strings.NewReader(`{"query":"snow","limit":4,"offset":2,"filter":{"minScore":0.3}}`))
	searchResponse := httptest.NewRecorder()
	ctx.handleV1SearchPhotos(searchResponse, searchRequest)
	assertPhotoResult(t, searchResponse)

	recommendRequest := httptest.NewRequest(http.MethodPost, "/recommend",
		strings.NewReader(`{"id":"seed","limit":4,"offset":2}`))
	recommendResponse := httptest.NewRecorder()
	ctx.handleV1RecommendPhotos(recommendResponse, recommendRequest)
	assertPhotoResult(t, recommendResponse)
	if queryCount != 2 {
		t.Fatalf("Qdrant query calls = %d, want 2", queryCount)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve embedding port: %v", err)
	}
	unavailableAddr := listener.Addr().String()
	_ = listener.Close()
	serverCtx.embeddingsServiceBaseUrl = "http://" + unavailableAddr
	searchResponse = httptest.NewRecorder()
	ctx.handleV1SearchPhotos(searchResponse, httptest.NewRequest(http.MethodPost, "/search",
		strings.NewReader(`{"query":"snow"}`)))
	if searchResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("search embedding failure status = %d, want %d", searchResponse.Code, http.StatusServiceUnavailable)
	}

	serverCtx.embeddingsServiceBaseUrl = embeddingServer.URL
	points.query = func(context.Context, *pb.QueryPoints) (*pb.QueryResponse, error) {
		return nil, status.Error(codes.Unavailable, "offline")
	}
	recommendResponse = httptest.NewRecorder()
	ctx.handleV1RecommendPhotos(recommendResponse, httptest.NewRequest(http.MethodPost, "/recommend",
		strings.NewReader(`{"id":"seed"}`)))
	if recommendResponse.Code != http.StatusServiceUnavailable {
		t.Fatalf("recommend failure status = %d, want %d", recommendResponse.Code, http.StatusServiceUnavailable)
	}
}

func TestPhotoLookupAndDeletionHandlers(t *testing.T) {
	getErr := false
	deleteErr := false
	points := &pointsTestServer{
		get: func(_ context.Context, req *pb.GetPoints) (*pb.GetResponse, error) {
			id := req.Ids[0].GetUuid()
			if getErr && id == "broken" {
				return nil, status.Error(codes.Unavailable, "offline")
			}
			if id == "missing" {
				return &pb.GetResponse{}, nil
			}
			return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: payloadWithPath("/photo.txt")}}}, nil
		},
		delete: func(context.Context, *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
			if deleteErr {
				return nil, status.Error(codes.Unavailable, "offline")
			}
			return &pb.PointsOperationResponse{}, nil
		},
	}
	serverCtx := startQdrantTestServer(t, points, &collectionsTestServer{})
	serverCtx.photosRootDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(serverCtx.photosRootDir, "photo.txt"), []byte("photo bytes"), 0o600); err != nil {
		t.Fatalf("write fixture photo: %v", err)
	}
	ctx := publicServerContext{serverContext: serverCtx}

	requestForID := func(id string) *http.Request {
		request := httptest.NewRequest(http.MethodGet, "/photos/"+id, nil)
		return mux.SetURLVars(request, map[string]string{"id": id})
	}

	response := httptest.NewRecorder()
	ctx.handleV1PhotosGetById(response, requestForID("found"))
	if response.Code != http.StatusOK || response.Body.String() != "photo bytes" ||
		response.Header().Get("Cache-Control") != "max-age=31556736, immutable" {
		t.Fatalf("photo lookup response = %d headers %v body %q", response.Code, response.Header(), response.Body)
	}
	response = httptest.NewRecorder()
	ctx.handleV1PhotosGetById(response, requestForID("missing"))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing photo status = %d, want %d", response.Code, http.StatusNotFound)
	}

	getErr = true
	response = httptest.NewRecorder()
	ctx.handleV1PhotosGetById(response, requestForID("broken"))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed photo lookup status = %d", response.Code)
	}

	response = httptest.NewRecorder()
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/photos/id/index", nil)
	ctx.handleV1PhotosDeleteFromIndexById(response,
		mux.SetURLVars(deleteRequest, map[string]string{"id": "id"}))
	if response.Code != http.StatusAccepted {
		t.Fatalf("successful delete status = %d, want %d", response.Code, http.StatusAccepted)
	}
	deleteErr = true
	response = httptest.NewRecorder()
	ctx.handleV1PhotosDeleteFromIndexById(response,
		mux.SetURLVars(deleteRequest, map[string]string{"id": "id"}))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed delete status = %d", response.Code)
	}
}

func TestPhotoWithWidthHandler(t *testing.T) {
	fixtureDir := t.TempDir()
	fixturePath := filepath.Join(fixtureDir, "photo.png")
	fixture := image.NewRGBA(image.Rect(0, 0, 8, 4))
	fixture.Set(1, 1, color.RGBA{R: 255, A: 255})
	fixture.Set(6, 2, color.RGBA{B: 255, A: 255})
	file, err := os.Create(fixturePath)
	if err != nil {
		t.Fatalf("create image fixture: %v", err)
	}
	if err := png.Encode(file, fixture); err != nil {
		_ = file.Close()
		t.Fatalf("encode image fixture: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close image fixture: %v", err)
	}

	orientation := int64(6)
	payload := payloadWithPath("/photo.png")
	payload[METADATA_EXIF] = &pb.Value{Kind: &pb.Value_StructValue{StructValue: &pb.Struct{
		Fields: map[string]*pb.Value{
			EXIF_ORIENTATION: {Kind: &pb.Value_IntegerValue{IntegerValue: orientation}},
		},
	}}}
	points := &pointsTestServer{
		get: func(_ context.Context, req *pb.GetPoints) (*pb.GetResponse, error) {
			if req.Ids[0].GetUuid() == "missing" {
				return &pb.GetResponse{}, nil
			}
			if req.Ids[0].GetUuid() == "broken" {
				return nil, status.Error(codes.Unavailable, "offline")
			}
			return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: payload}}}, nil
		},
	}
	serverCtx := startQdrantTestServer(t, points, &collectionsTestServer{})
	serverCtx.photosRootDir = fixtureDir
	ctx := publicServerContext{serverContext: serverCtx}
	makeRequest := func(id, width string) *http.Request {
		request := httptest.NewRequest(http.MethodGet, "/photos/"+id+"/"+width, nil)
		return mux.SetURLVars(request, map[string]string{"id": id, "width": width})
	}

	response := httptest.NewRecorder()
	ctx.handleV1PhotosWithWidthGetById(response, makeRequest("found", "4"))
	if response.Code != http.StatusOK ||
		response.Header().Get("Content-Type") != "image/jpeg" ||
		response.Header().Get("Cache-Control") != "max-age=31556736, immutable" {
		t.Fatalf("resized photo response = %d headers %v", response.Code, response.Header())
	}
	decoded, err := jpeg.Decode(response.Body)
	if err != nil {
		t.Fatalf("decode resized JPEG: %v", err)
	}
	if bounds := decoded.Bounds(); bounds.Dx() != 2 || bounds.Dy() != 4 {
		t.Fatalf("resized image bounds = %v, want 2x4 after orientation", bounds)
	}

	response = httptest.NewRecorder()
	ctx.handleV1PhotosWithWidthGetById(response, makeRequest("missing", "4"))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing resized photo status = %d", response.Code)
	}
	response = httptest.NewRecorder()
	ctx.handleV1PhotosWithWidthGetById(response, makeRequest("broken", "4"))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed resized photo lookup status = %d", response.Code)
	}
	response = httptest.NewRecorder()
	ctx.handleV1PhotosWithWidthGetById(response, makeRequest("found", "4x"))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid width status = %d", response.Code)
	}

	serverCtx.photosRootDir = filepath.Join(fixtureDir, "does-not-exist")
	response = httptest.NewRecorder()
	ctx.handleV1PhotosWithWidthGetById(response, makeRequest("found", "4"))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("missing image file status = %d", response.Code)
	}
}

func TestRespondForError(t *testing.T) {
	ctx := publicServerContext{}
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "recoverable", err: EmbeddingServerUnavailable, wantStatus: http.StatusServiceUnavailable, wantCode: "embedding_server_unavailable"},
		{name: "nonrecoverable", err: &photoSearchError{code: "broken", message: "broken", recoverable: false}, wantStatus: http.StatusInternalServerError, wantCode: "broken"},
		{name: "generic", err: status.Error(codes.InvalidArgument, "bad request"), wantStatus: http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			ctx.respondForError(test.err, response)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if test.wantCode != "" {
				var body map[string]string
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode error body: %v", err)
				}
				if body["code"] != test.wantCode {
					t.Fatalf("error code = %q, want %q", body["code"], test.wantCode)
				}
			}
		})
	}
}

func TestImageUtilities(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 3))
	orientations := []int64{1, 2, 3, 4, 5, 6, 7, 8, 99}
	for _, orientation := range orientations {
		t.Run(string(rune('0'+orientation)), func(t *testing.T) {
			got := realignImage(img, orientation)
			wantWidth, wantHeight := 2, 3
			if orientation >= 5 && orientation <= 8 {
				wantWidth, wantHeight = 3, 2
			}
			if got.Bounds().Dx() != wantWidth || got.Bounds().Dy() != wantHeight {
				t.Fatalf("orientation %d bounds = %v, want %dx%d", orientation, got.Bounds(), wantWidth, wantHeight)
			}
		})
	}

	imagePath := filepath.Join(t.TempDir(), "image.png")
	file, err := os.Create(imagePath)
	if err != nil {
		t.Fatalf("create resize fixture: %v", err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatalf("encode resize fixture: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close resize fixture: %v", err)
	}
	resized, err := resizeImage(imagePath, 1)
	if err != nil || resized.Bounds().Dx() != 1 {
		t.Fatalf("resizeImage() = (%v, %v), want width 1", resized, err)
	}
	if _, err := resizeImage(filepath.Join(t.TempDir(), "missing.jpg"), 1); err == nil {
		t.Fatal("resizeImage() succeeded for a missing image")
	}
}

func assertPhotoResult(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("photo result response = %d headers %v body %s", response.Code, response.Header(), response.Body)
	}
	var body models.PhotoResultsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode photo results: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].Id != "photo-id" || body.Items[0].Path != "/photo.jpg" {
		t.Fatalf("photo results = %#v", body.Items)
	}
}
