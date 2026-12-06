package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/inventory-api/internal/grpcapi"
	"rtk-hackaton/inventory-api/internal/httpapi"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/inventory-api/internal/postgres"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	store, err := postgres.Open(startup, connectionString())
	cancel()
	if err != nil {
		return err
	}
	defer store.Close()

	service := inventory.NewService(inventory.NewPersistentStore(store))
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		started := time.Now()
		response, err := handler(ctx, req)
		requestID := ""
		if values := metadata.ValueFromIncomingContext(ctx, "x-request-id"); len(values) > 0 {
			requestID = values[0]
		}
		log.Printf("service=inventory-api transport=grpc request_id=%s method=%q grpc_code=%s duration_ms=%d", requestID, info.FullMethod, status.Code(err), time.Since(started).Milliseconds())
		return response, err
	}))
	inventoryv1.RegisterInventoryServiceServer(grpcServer, grpcapi.New(service))
	healthv1.RegisterHealthServer(grpcServer, grpcapi.Health{Ping: store.Ping})
	listener, err := net.Listen("tcp", env("GRPC_ADDR", ":9090"))
	if err != nil {
		return err
	}
	defer listener.Close()

	handler := store.Idempotent(httpapi.NewHandler(service, store.Ping))
	if os.Getenv("XSTACK_DEMO_TOOLS") == "true" {
		handler = httpapi.DemoReset(handler, store.ResetDemo)
	}
	server := &http.Server{
		Addr: env("HTTP_ADDR", ":8080"), Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 12 * time.Second, IdleTimeout: 60 * time.Second,
	}
	failures := make(chan error, 2)
	go func() { failures <- grpcServer.Serve(listener) }()
	go func() { failures <- server.ListenAndServe() }()
	log.Printf("inventory-api: http=%s grpc=%s", server.Addr, listener.Addr())

	select {
	case err = <-failures:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	grpcServer.Stop()
	if shutdownErr := server.Shutdown(shutdown); shutdownErr != nil {
		return shutdownErr
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, grpc.ErrServerStopped) {
		return fmt.Errorf("serve inventory: %w", err)
	}
	return nil
}

func connectionString() string {
	if value := os.Getenv("DATABASE_URL"); value != "" {
		return value
	}
	database := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(env("POSTGRES_USER", "rtk"), os.Getenv("POSTGRES_PASSWORD")),
		Host:   net.JoinHostPort(env("POSTGRES_HOST", "postgres"), env("POSTGRES_PORT", "5432")),
		Path:   "/" + env("POSTGRES_DB", "rtk"), RawQuery: "sslmode=disable",
	}
	return database.String()
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
