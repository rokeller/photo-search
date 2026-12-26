package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestInternalIndexRoutesAndHandlers(t *testing.T) {
	failCalls := false
	points := &pointsTestServer{
		scroll: func(_ context.Context, req *pb.ScrollPoints) (*pb.ScrollResponse, error) {
			if req.GetLimit() == 99 {
				return nil, status.Error(codes.Internal, "scroll failed")
			}
			if req.GetLimit() != 100 && req.GetLimit() != 2 {
				t.Errorf("scroll limit = %d", req.GetLimit())
			}
			return &pb.ScrollResponse{
				Result: []*pb.RetrievedPoint{{Payload: payloadWithPath("/photo.jpg")}},
			}, nil
		},
		upsert: func(_ context.Context, req *pb.UpsertPoints) (*pb.PointsOperationResponse, error) {
			if failCalls {
				return nil, status.Error(codes.Unavailable, "upsert failed")
			}
			if len(req.Points) != 1 {
				t.Errorf("upsert points = %d, want one", len(req.Points))
			}
			if got := req.Points[0].Payload[METADATA_EXIF].GetStructValue().Fields["Count"].GetIntegerValue(); got != 7 {
				t.Errorf("EXIF Count = %d, want 7", got)
			}
			return &pb.PointsOperationResponse{}, nil
		},
		delete: func(_ context.Context, req *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
			if failCalls {
				return nil, status.Error(codes.Unavailable, "delete failed")
			}
			if len(req.GetPoints().GetPoints().Ids) != 1 {
				t.Errorf("delete request = %v", req)
			}
			return &pb.PointsOperationResponse{}, nil
		},
	}
	ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
	srv := NewInternalServer(ctx)
	if srv.Addr != ":8081" {
		t.Fatalf("internal server address = %q, want :8081", srv.Addr)
	}
	health := httptest.NewRecorder()
	srv.Handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/_health/internal", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("internal health status = %d, want %d", health.Code, http.StatusOK)
	}

	internal := internalServerContext{serverContext: ctx}
	router := mux.NewRouter()
	internal.addV1API(router)

	tests := []struct {
		name       string
		method     string
		target     string
		content    string
		body       string
		wantStatus int
		wantBody   string
	}{
		{
			name:       "get index with pagination",
			method:     http.MethodGet,
			target:     "/index?size=2&offset=previous",
			wantStatus: http.StatusOK,
			wantBody:   `{"values":["/photo.jpg"]}`,
		},
		{
			name:       "get index defaults invalid size",
			method:     http.MethodGet,
			target:     "/index?size=invalid",
			wantStatus: http.StatusOK,
			wantBody:   `{"values":["/photo.jpg"]}`,
		},
		{
			name:       "post index",
			method:     http.MethodPost,
			target:     "/index",
			content:    "application/json",
			body:       `{"items":[{"p":{"path":"/photo.jpg","exif":{"Count":7}},"v":[0.1,0.2]}]}`,
			wantStatus: http.StatusOK,
			wantBody:   `{"success":true}`,
		},
		{
			name:       "remove from index",
			method:     http.MethodPost,
			target:     "/index/remove",
			content:    "application/json",
			body:       `{"paths":["/photo.jpg"]}`,
			wantStatus: http.StatusOK,
			wantBody:   `{"success":true}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.target, strings.NewReader(test.body))
			if test.content != "" {
				request.Header.Set("Content-Type", test.content)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", response.Code, test.wantStatus, response.Body)
			}
			var got any
			var want any
			if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if err := json.Unmarshal([]byte(test.wantBody), &want); err != nil {
				t.Fatalf("decode expected response: %v", err)
			}
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(want)
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("body = %s, want %s", gotJSON, wantJSON)
			}
		})
	}

	failCalls = true
	for _, test := range []struct {
		name   string
		method string
		target string
		body   string
	}{
		{name: "get error", method: http.MethodGet, target: "/index?size=99"},
		{name: "upsert error", method: http.MethodPost, target: "/index", body: `{"items":[]}`},
		{name: "delete error", method: http.MethodPost, target: "/index/remove", body: `{"paths":[]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.target, strings.NewReader(test.body))
			if test.method == http.MethodPost {
				request.Header.Set("Content-Type", "application/json")
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
			}
		})
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/index", strings.NewReader(`{"items":[]}`)))
	if response.Code != http.StatusNotFound {
		t.Fatalf("POST without JSON content type status = %d, want %d", response.Code, http.StatusNotFound)
	}
}
