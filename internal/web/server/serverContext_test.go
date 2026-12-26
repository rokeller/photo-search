package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/qdrant/go-client/qdrant"
	"github.com/rokeller/photo-search/internal/web/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCollectionInitialization(t *testing.T) {
	t.Run("existing collection", func(t *testing.T) {
		collections := &collectionsTestServer{
			get: func(_ context.Context, req *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
				if req.CollectionName != "photos" {
					t.Errorf("collection = %q, want photos", req.CollectionName)
				}
				return &pb.GetCollectionInfoResponse{}, nil
			},
		}
		ctx := startQdrantTestServer(t, &pointsTestServer{}, collections)
		got, err := ctx.ensureCollection()
		if err != nil || got != ctx {
			t.Fatalf("ensureCollection() = (%p, %v), want (%p, nil)", got, err, ctx)
		}
	})

	t.Run("create missing collection", func(t *testing.T) {
		collections := &collectionsTestServer{
			get: func(context.Context, *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
				return nil, status.Error(codes.NotFound, "missing")
			},
			create: func(_ context.Context, req *pb.CreateCollection) (*pb.CollectionOperationResponse, error) {
				vectors := req.GetVectorsConfig().GetParams()
				if req.CollectionName != "photos" || vectors.GetSize() != 512 || vectors.GetDistance() != pb.Distance_Cosine {
					t.Errorf("create request has unexpected collection configuration: %v", req)
				}
				return &pb.CollectionOperationResponse{}, nil
			},
		}
		ctx := startQdrantTestServer(t, &pointsTestServer{}, collections)
		if got, err := ctx.ensureCollection(); err != nil || got != ctx {
			t.Fatalf("ensureCollection() = (%p, %v), want (%p, nil)", got, err, ctx)
		}
	})

	t.Run("unavailable database", func(t *testing.T) {
		collections := &collectionsTestServer{
			get: func(context.Context, *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
				return nil, status.Error(codes.Unavailable, "offline")
			},
		}
		ctx := startQdrantTestServer(t, &pointsTestServer{}, collections)
		if got, err := ctx.ensureCollection(); got != nil || !errors.Is(err, VectorDatabaseUnavailable) {
			t.Fatalf("ensureCollection() = (%p, %v), want unavailable error", got, err)
		}
	})

	t.Run("unexpected collection error", func(t *testing.T) {
		collections := &collectionsTestServer{
			get: func(context.Context, *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
				return nil, status.Error(codes.Internal, "failed")
			},
		}
		ctx := startQdrantTestServer(t, &pointsTestServer{}, collections)
		if got, err := ctx.ensureCollection(); got != nil || status.Code(err) != codes.Internal {
			t.Fatalf("ensureCollection() = (%p, %v), want internal error", got, err)
		}
	})

	t.Run("create error", func(t *testing.T) {
		createErr := status.Error(codes.PermissionDenied, "cannot create")
		collections := &collectionsTestServer{
			get: func(context.Context, *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
				return nil, status.Error(codes.NotFound, "missing")
			},
			create: func(context.Context, *pb.CreateCollection) (*pb.CollectionOperationResponse, error) {
				return nil, createErr
			},
		}
		ctx := startQdrantTestServer(t, &pointsTestServer{}, collections)
		if got, err := ctx.ensureCollection(); got != nil || status.Code(err) != codes.PermissionDenied {
			t.Fatalf("ensureCollection() = (%p, %v), want permission denied", got, err)
		}
	})
}

func TestNewServerContextAndClose(t *testing.T) {
	collections := &collectionsTestServer{
		get: func(context.Context, *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
			return &pb.GetCollectionInfoResponse{}, nil
		},
	}
	template := startQdrantTestServer(t, &pointsTestServer{}, collections)
	configPath := filepath.Join(t.TempDir(), "oauth.yaml")
	if err := os.WriteFile(configPath, []byte("clientId: client\nauthority: https://login.example/\nscopes: []\naudience: api\nissuer: https://login.example/\n"), 0o600); err != nil {
		t.Fatalf("write OAuth settings: %v", err)
	}

	ctx, err := NewServerContext(template.conn.Target(), "photos", "http://embed.example/", "/photos", configPath, "/spa")
	if err != nil {
		t.Fatalf("NewServerContext: %v", err)
	}
	if ctx.embeddingsServiceBaseUrl != "http://embed.example" || ctx.photosRootDir != "/photos" ||
		ctx.spaRootDir != "/spa" || ctx.oauthSettings.ClientId != "client" {
		t.Fatalf("server context fields = %#v", ctx)
	}
	if err := ctx.Close(); err != nil {
		t.Fatalf("Close server context: %v", err)
	}
}

func TestLoadOAuthSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "oauth.yaml")
	config := "clientId: browser-client\nauthority: https://login.example/\nscopes:\n  - photos.read\naudience: photos-api\nissuer: https://login.example/\n"
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatalf("write OAuth config: %v", err)
	}

	settings := loadOAuthSettings(configPath)
	if settings.ClientId != "browser-client" || settings.Authority != "https://login.example/" ||
		settings.Audience != "photos-api" || settings.Issuer != "https://login.example/" ||
		len(settings.Scopes) != 1 || settings.Scopes[0] != "photos.read" {
		t.Fatalf("loaded OAuth settings = %#v", settings)
	}
}

func TestPointMutationMethods(t *testing.T) {
	t.Run("upsert", func(t *testing.T) {
		timestamp := int64(1234)
		points := &pointsTestServer{
			upsert: func(_ context.Context, req *pb.UpsertPoints) (*pb.PointsOperationResponse, error) {
				if req.CollectionName != "photos" || len(req.Points) != 1 {
					t.Errorf("upsert request = %v", req)
				}
				point := req.Points[0]
				if point.Id.GetUuid() != pathHash("/one.jpg") ||
					point.Payload[METADATA_PATH].GetStringValue() != "/one.jpg" ||
					point.Payload[METADATA_TIMESTAMP].GetIntegerValue() != timestamp ||
					point.Vectors.GetVector().Data[0] != 0.5 {
					t.Errorf("upsert point = %v", point)
				}
				return &pb.PointsOperationResponse{}, nil
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		item := &models.ItemToIndex{
			Payload: models.ItemPayload{Path: "/one.jpg", Timestamp: &timestamp, Exif: map[string]any{"Make": "camera"}},
			Vector:  []float32{0.5, 0.25},
		}
		if err := ctx.upsert([]*models.ItemToIndex{item}); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	})

	t.Run("upsert without timestamp and unavailable mapping", func(t *testing.T) {
		points := &pointsTestServer{
			upsert: func(_ context.Context, req *pb.UpsertPoints) (*pb.PointsOperationResponse, error) {
				if _, ok := req.Points[0].Payload[METADATA_TIMESTAMP]; ok {
					t.Error("upsert included timestamp when none was provided")
				}
				return nil, status.Error(codes.Unavailable, "offline")
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		err := ctx.upsert([]*models.ItemToIndex{{Payload: models.ItemPayload{Path: "/one.jpg"}}})
		if !errors.Is(err, VectorDatabaseUnavailable) {
			t.Fatalf("upsert error = %v, want unavailable", err)
		}
	})

	t.Run("delete", func(t *testing.T) {
		points := &pointsTestServer{
			delete: func(_ context.Context, req *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
				ids := req.GetPoints().GetPoints().Ids
				if req.CollectionName != "photos" || len(ids) != 1 || ids[0].GetUuid() != pathHash("/one.jpg") {
					t.Errorf("delete request = %v", req)
				}
				return &pb.PointsOperationResponse{}, nil
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		if err := ctx.delete([]string{"/one.jpg"}); err != nil {
			t.Fatalf("delete: %v", err)
		}
	})

	t.Run("delete error", func(t *testing.T) {
		points := &pointsTestServer{
			delete: func(context.Context, *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
				return nil, status.Error(codes.DeadlineExceeded, "timeout")
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		if err := ctx.delete(nil); !errors.Is(err, VectorDatabaseUnavailable) {
			t.Fatalf("delete error = %v, want unavailable", err)
		}
	})

	t.Run("delete error passthrough", func(t *testing.T) {
		points := &pointsTestServer{
			delete: func(context.Context, *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
				return nil, status.Error(codes.InvalidArgument, "bad request")
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		if err := ctx.delete(nil); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("delete error = %v, want invalid argument", err)
		}
	})
}

func TestPhotoPathAndPayloadMethods(t *testing.T) {
	t.Run("page of paths", func(t *testing.T) {
		points := &pointsTestServer{
			scroll: func(_ context.Context, req *pb.ScrollPoints) (*pb.ScrollResponse, error) {
				if req.CollectionName != "photos" || req.GetLimit() != 2 || req.GetOffset().GetUuid() != "next" {
					t.Errorf("scroll request = %v", req)
				}
				return &pb.ScrollResponse{
					Result: []*pb.RetrievedPoint{
						{Payload: payloadWithPath("/a.jpg")},
						{Payload: payloadWithPath("/b.jpg")},
					},
					NextPageOffset: pb.NewID("more"),
				}, nil
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		offset := "next"
		got, err := ctx.getPhotoPaths(2, &offset, context.Background())
		if err != nil || len(got.Values) != 2 || got.Values[0] != "/a.jpg" || got.Values[1] != "/b.jpg" ||
			got.NextOffset == nil || *got.NextOffset != "more" {
			t.Fatalf("getPhotoPaths() = (%#v, %v)", got, err)
		}
	})

	t.Run("scroll error", func(t *testing.T) {
		points := &pointsTestServer{
			scroll: func(context.Context, *pb.ScrollPoints) (*pb.ScrollResponse, error) {
				return nil, status.Error(codes.Unavailable, "offline")
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		if got, err := ctx.getPhotoPaths(1, nil, context.Background()); got != nil || status.Code(err) != codes.Unavailable {
			t.Fatalf("getPhotoPaths() = (%#v, %v), want unavailable", got, err)
		}
	})

	t.Run("payload found and missing", func(t *testing.T) {
		points := &pointsTestServer{
			get: func(_ context.Context, req *pb.GetPoints) (*pb.GetResponse, error) {
				if req.CollectionName != "photos" || len(req.Ids) != 1 || req.Ids[0].GetUuid() != "id" {
					t.Errorf("get request = %v", req)
				}
				return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: payloadWithPath("/photo.jpg")}}}, nil
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		payload, err := ctx.getPayloadById("id")
		if err != nil || payload[METADATA_PATH].GetStringValue() != "/photo.jpg" {
			t.Fatalf("getPayloadById() = (%v, %v)", payload, err)
		}
		points.get = func(context.Context, *pb.GetPoints) (*pb.GetResponse, error) {
			return &pb.GetResponse{}, nil
		}
		if payload, err := ctx.getPayloadById("missing"); err != nil || payload != nil {
			t.Fatalf("missing getPayloadById() = (%v, %v), want (nil, nil)", payload, err)
		}
	})

	t.Run("payload unavailable and delete by id", func(t *testing.T) {
		points := &pointsTestServer{
			get: func(context.Context, *pb.GetPoints) (*pb.GetResponse, error) {
				return nil, status.Error(codes.DeadlineExceeded, "timeout")
			},
			delete: func(_ context.Context, req *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
				if req.GetPoints().GetPoints().Ids[0].GetUuid() != "id" {
					t.Errorf("delete by id request = %v", req)
				}
				return &pb.PointsOperationResponse{}, nil
			},
		}
		ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
		if payload, err := ctx.getPayloadById("id"); payload != nil || !errors.Is(err, VectorDatabaseUnavailable) {
			t.Fatalf("getPayloadById() = (%v, %v), want unavailable", payload, err)
		}
		if err := ctx.deleteFromIndexById("id"); err != nil {
			t.Fatalf("deleteFromIndexById: %v", err)
		}
	})
}

func TestEmbeddingRequests(t *testing.T) {
	t.Run("success encodes query", func(t *testing.T) {
		embeddingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/v1/embed" ||
				r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("embedding request = %s %s headers %v", r.Method, r.URL, r.Header)
			}
			if err := r.ParseForm(); err != nil || r.Form.Get("query") != "snow & ice" {
				t.Errorf("embedding form = %v (parse error %v)", r.Form, err)
			}
			_, _ = fmt.Fprint(w, `{"v":[0.25,-0.75]}`)
		}))
		defer embeddingServer.Close()

		ctx := &serverContext{embeddingsServiceBaseUrl: strings.TrimSuffix(embeddingServer.URL, "/")}
		got, err := ctx.getEmbedding("snow & ice")
		if err != nil || len(got) != 2 || got[0] != 0.25 || got[1] != -0.75 {
			t.Fatalf("getEmbedding() = (%v, %v)", got, err)
		}
	})

	t.Run("invalid URL", func(t *testing.T) {
		if _, err := (&serverContext{embeddingsServiceBaseUrl: "://invalid"}).getEmbedding("query"); err == nil {
			t.Fatal("getEmbedding() unexpectedly accepted malformed URL")
		}
	})

	t.Run("invalid response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, "not JSON")
		}))
		defer srv.Close()
		ctx := &serverContext{embeddingsServiceBaseUrl: srv.URL}
		if _, err := ctx.getEmbedding("query"); err == nil {
			t.Fatal("getEmbedding() unexpectedly accepted malformed JSON")
		}
	})

	t.Run("connection refused", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("reserve embedding port: %v", err)
		}
		addr := listener.Addr().String()
		if err := listener.Close(); err != nil {
			t.Fatalf("release embedding port: %v", err)
		}
		ctx := &serverContext{embeddingsServiceBaseUrl: "http://" + addr}
		if _, err := ctx.getEmbedding("query"); !errors.Is(err, EmbeddingServerUnavailable) {
			t.Fatalf("getEmbedding() error = %v, want unavailable", err)
		}
	})
}

func TestSearchAndRecommend(t *testing.T) {
	embeddingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"v":[1,2]}`)
	}))
	defer embeddingServer.Close()

	queryCalls := 0
	points := &pointsTestServer{
		query: func(_ context.Context, req *pb.QueryPoints) (*pb.QueryResponse, error) {
			queryCalls++
			if req.CollectionName != "photos" || req.GetLimit() != 3 {
				t.Errorf("query request = %v", req)
			}
			return &pb.QueryResponse{Result: []*pb.ScoredPoint{{
				Id:      pb.NewID("photo-id"),
				Payload: payloadWithPath("/photo.jpg"),
			}}}, nil
		},
	}
	ctx := startQdrantTestServer(t, points, &collectionsTestServer{})
	ctx.embeddingsServiceBaseUrl = embeddingServer.URL
	offset := uint(2)
	filter := &models.PhotoFilter{MinScore: float32Ptr(0.5)}

	searchResult, err := ctx.search("a query", 3, &offset, filter)
	if err != nil || len(searchResult.Items) != 1 || searchResult.Items[0].Id != "photo-id" ||
		searchResult.Items[0].Path != "/photo.jpg" {
		t.Fatalf("search() = (%#v, %v)", searchResult, err)
	}
	recommendResult, err := ctx.recommend("photo-id", 3, &offset, filter)
	if err != nil || len(recommendResult.Items) != 1 || queryCalls != 2 {
		t.Fatalf("recommend() = (%#v, %v), query calls = %d", recommendResult, err, queryCalls)
	}

	points.query = func(context.Context, *pb.QueryPoints) (*pb.QueryResponse, error) {
		return nil, status.Error(codes.Unavailable, "offline")
	}
	if result, err := ctx.recommend("photo-id", 1, nil, nil); result != nil || !errors.Is(err, VectorDatabaseUnavailable) {
		t.Fatalf("recommend unavailable = (%#v, %v)", result, err)
	}
	if result, err := ctx.search("query", 1, nil, nil); result != nil || !errors.Is(err, VectorDatabaseUnavailable) {
		t.Fatalf("search unavailable = (%#v, %v)", result, err)
	}

	ctx.embeddingsServiceBaseUrl = "://invalid"
	if result, err := ctx.search("query", 1, nil, nil); result != nil || err == nil {
		t.Fatalf("search embedding error = (%#v, %v)", result, err)
	}
}

func TestServerContextHelpers(t *testing.T) {
	if got, want := pathHash("test"), "ccb19ba61c4c0873d391e987982fbbd3"; got != want {
		t.Fatalf("pathHash(test) = %q, want %q", got, want)
	}

	fields := exifTagsToPayloadFields(map[string]any{
		"bool":  true,
		"int":   json.Number("42"),
		"float": json.Number("1.25"),
		"text":  "camera",
		"list":  []any{"wide", json.Number("2")},
		"null":  nil,
	})
	_, listValue := fields["list"].Kind.(*pb.Value_ListValue)
	if !fields["bool"].GetBoolValue() ||
		fields["int"].GetIntegerValue() != 42 ||
		fields["float"].GetDoubleValue() != 1.25 ||
		fields["text"].GetStringValue() != "camera" ||
		!listValue ||
		fields["null"].GetNullValue() != pb.NullValue_NULL_VALUE {
		t.Fatalf("EXIF values were not converted as expected: %v", fields)
	}
	if _, err := exifTagValueToFieldValue(json.Number("not-a-number")); err == nil {
		t.Fatal("invalid EXIF number did not return an error")
	}
	if value, err := exifTagValueToFieldValue(struct{}{}); err == nil || value != nil {
		t.Fatalf("unsupported EXIF value = (%v, %v), want error", value, err)
	}

	payload := payloadWithPath("/sample.jpg")
	if got := *getPathFromPayload(payload); got != "/sample.jpg" {
		t.Fatalf("path from payload = %q", got)
	}
	if got := getTimestampFromPayload(payload); got != nil {
		t.Fatalf("missing timestamp = %v, want nil", got)
	}
	payload[METADATA_TIMESTAMP] = &pb.Value{Kind: &pb.Value_IntegerValue{IntegerValue: 42}}
	if got := getTimestampFromPayload(payload); got == nil || *got != 42 {
		t.Fatalf("timestamp from payload = %v, want 42", got)
	}
	payload[METADATA_EXIF] = &pb.Value{Kind: &pb.Value_StructValue{StructValue: &pb.Struct{
		Fields: map[string]*pb.Value{
			EXIF_ORIENTATION: {Kind: &pb.Value_DoubleValue{DoubleValue: 6}},
			"Make":           {Kind: &pb.Value_StringValue{StringValue: "camera"}},
		},
	}}}
	if got := getOrientationFromPayload(payload); got == nil || *got != 6 {
		t.Fatalf("double orientation = %v, want 6", got)
	}
	if got := getExifFieldFromPayload(payload, "Make").GetStringValue(); got != "camera" {
		t.Fatalf("EXIF make = %q", got)
	}
	payload[METADATA_EXIF].GetStructValue().Fields[EXIF_ORIENTATION] = &pb.Value{
		Kind: &pb.Value_IntegerValue{IntegerValue: 3},
	}
	if got := getOrientationFromPayload(payload); got == nil || *got != 3 {
		t.Fatalf("integer orientation = %v, want 3", got)
	}
	payload[METADATA_EXIF].GetStructValue().Fields[EXIF_ORIENTATION] = &pb.Value{
		Kind: &pb.Value_StringValue{StringValue: "bad"},
	}
	if got := getOrientationFromPayload(payload); got != nil {
		t.Fatalf("invalid orientation = %v, want nil", got)
	}
	payloadWithoutOrientation := payloadWithPath("/sample.jpg")
	payloadWithoutOrientation[METADATA_EXIF] = &pb.Value{Kind: &pb.Value_StructValue{StructValue: &pb.Struct{Fields: map[string]*pb.Value{}}}}
	if got := getOrientationFromPayload(payloadWithoutOrientation); got != nil {
		t.Fatalf("missing orientation = %v, want nil", got)
	}

	before, after := int64(100), int64(200)
	filter := makeQdrantFilter(&models.PhotoFilter{NotBefore: &before, NotAfter: &after})
	if filter == nil || len(filter.Must) != 1 || len(filter.Should) != 0 {
		t.Fatalf("timestamp filter = %v", filter)
	}
	rangeFilter := filter.Must[0].GetField().Range
	if rangeFilter.GetGte() != float64(before) || rangeFilter.GetLt() != float64(after) {
		t.Fatalf("timestamp range = %v", rangeFilter)
	}
	if got := makeQdrantFilter(nil); got != nil {
		t.Fatalf("nil filter = %v, want nil", got)
	}
	if got := makeQdrantFilter(&models.PhotoFilter{}); got != nil {
		t.Fatalf("empty filter = %v, want nil", got)
	}

	onThisDay := time.Date(2024, time.March, 4, 12, 0, 0, 0, time.UTC).Unix()
	filter = makeQdrantFilter(&models.PhotoFilter{OnThisDay: &onThisDay})
	if filter == nil || len(filter.Should) == 0 {
		t.Fatalf("on-this-day filter = %v", filter)
	}
}

func payloadWithPath(path string) map[string]*pb.Value {
	return map[string]*pb.Value{
		METADATA_PATH: {Kind: &pb.Value_StringValue{StringValue: path}},
	}
}

func float32Ptr(value float32) *float32 {
	return &value
}
