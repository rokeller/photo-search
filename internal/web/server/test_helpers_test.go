package server

import (
	"context"
	"net"
	"testing"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type pointsTestServer struct {
	pb.UnimplementedPointsServer
	scroll func(context.Context, *pb.ScrollPoints) (*pb.ScrollResponse, error)
	upsert func(context.Context, *pb.UpsertPoints) (*pb.PointsOperationResponse, error)
	delete func(context.Context, *pb.DeletePoints) (*pb.PointsOperationResponse, error)
	get    func(context.Context, *pb.GetPoints) (*pb.GetResponse, error)
	query  func(context.Context, *pb.QueryPoints) (*pb.QueryResponse, error)
}

func (s *pointsTestServer) Scroll(ctx context.Context, req *pb.ScrollPoints) (*pb.ScrollResponse, error) {
	if s.scroll != nil {
		return s.scroll(ctx, req)
	}
	return nil, status.Error(12, "unexpected Scroll")
}

func (s *pointsTestServer) Upsert(ctx context.Context, req *pb.UpsertPoints) (*pb.PointsOperationResponse, error) {
	if s.upsert != nil {
		return s.upsert(ctx, req)
	}
	return nil, status.Error(12, "unexpected Upsert")
}

func (s *pointsTestServer) Delete(ctx context.Context, req *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
	if s.delete != nil {
		return s.delete(ctx, req)
	}
	return nil, status.Error(12, "unexpected Delete")
}

func (s *pointsTestServer) Get(ctx context.Context, req *pb.GetPoints) (*pb.GetResponse, error) {
	if s.get != nil {
		return s.get(ctx, req)
	}
	return nil, status.Error(12, "unexpected Get")
}

func (s *pointsTestServer) Query(ctx context.Context, req *pb.QueryPoints) (*pb.QueryResponse, error) {
	if s.query != nil {
		return s.query(ctx, req)
	}
	return nil, status.Error(12, "unexpected Query")
}

type collectionsTestServer struct {
	pb.UnimplementedCollectionsServer
	get    func(context.Context, *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error)
	create func(context.Context, *pb.CreateCollection) (*pb.CollectionOperationResponse, error)
}

func (s *collectionsTestServer) Get(ctx context.Context, req *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
	if s.get != nil {
		return s.get(ctx, req)
	}
	return nil, status.Error(12, "unexpected Get collection")
}

func (s *collectionsTestServer) Create(ctx context.Context, req *pb.CreateCollection) (*pb.CollectionOperationResponse, error) {
	if s.create != nil {
		return s.create(ctx, req)
	}
	return nil, status.Error(12, "unexpected Create collection")
}

func startQdrantTestServer(t *testing.T, points *pointsTestServer, collections *collectionsTestServer) *serverContext {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for Qdrant test server: %v", err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterPointsServer(grpcServer, points)
	pb.RegisterCollectionsServer(grpcServer, collections)
	go func() {
		_ = grpcServer.Serve(listener)
	}()

	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		grpcServer.Stop()
		t.Fatalf("create Qdrant test client: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
		grpcServer.Stop()
	})

	return &serverContext{conn: conn, coll: "photos"}
}
