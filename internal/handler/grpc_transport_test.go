package handler

import (
	"context"
	"net"
	"testing"
	"time"

	moviepb "my-go-app/api/proto"
	"my-go-app/internal/domain"
	"my-go-app/internal/testutil"
	"my-go-app/internal/usecase"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

func TestGRPCMovieServiceOverTransport(t *testing.T) {
	storage := testutil.NewMovieStorage(domain.Movie{
		ID: 1, Title: "Solaris", Year: 1972, Director: "Andrei Tarkovsky",
	})
	server := grpc.NewServer(grpc.UnaryInterceptor(
		func(ctx context.Context, request any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			return next(ctx, request)
		},
	))
	moviepb.RegisterMovieServiceServer(server, NewGRPCServer(usecase.NewService(storage)))

	listener := bufconn.Listen(1 << 20)
	t.Cleanup(server.Stop)
	go func() { _ = server.Serve(listener) }()

	conn, err := grpc.NewClient(
		"passthrough:///catalog",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := moviepb.NewMovieServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := client.LoadMovies(ctx, &moviepb.LoadMoviesRequest{From: 1, To: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.GetMovies()) != 1 || len(result.GetErrors()) != 1 {
		t.Fatalf("unexpected range result: %v", result)
	}
	movie := result.GetMovies()[0]
	if movie.GetId() != 1 || movie.GetTitle() != "Solaris" || movie.GetYear() != 1972 || movie.GetDirector() != "Andrei Tarkovsky" {
		t.Fatalf("unexpected movie: %v", movie)
	}
	if missing := result.GetErrors()[0]; missing.GetId() != 2 || missing.GetMessage() == "" {
		t.Fatalf("unexpected missing movie error: %v", missing)
	}

	last, err := client.GetLastMovie(ctx, &moviepb.GetLastMovieRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if last.GetId() != movie.GetId() || last.GetTitle() != movie.GetTitle() {
		t.Fatalf("unexpected last movie: %v", last)
	}
}
