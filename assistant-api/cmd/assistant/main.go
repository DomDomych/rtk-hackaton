package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"rtk-hackaton/assistant-api/internal/platform"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	database := url.URL{Scheme: "postgres", Host: net.JoinHostPort(env("POSTGRES_HOST", "postgres"), "5432"), User: url.UserPassword(os.Getenv("POSTGRES_USER"), os.Getenv("POSTGRES_PASSWORD")), Path: "/" + os.Getenv("POSTGRES_DB"), RawQuery: "sslmode=disable"}
	pool, err := pgxpool.New(ctx, database.String())
	if err != nil {
		return err
	}
	defer pool.Close()
	store := platform.Store{Pool: pool}
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = store.Init(startup)
	cancel()
	if err != nil {
		return err
	}
	location, err := time.LoadLocation(env("ASSISTANT_TIME_ZONE", "Europe/Moscow"))
	if err != nil {
		return err
	}
	backend := platform.Backend{
		Client:    &http.Client{Timeout: 12 * time.Second},
		Inventory: env("INVENTORY_URL", "http://inventory-api:8080"),
		Logistics: env("LOGISTICS_URL", "http://logistics-api:8080"),
		Forecast:  env("FORECAST_URL", "http://forecast-api:8080"),
		ModelURL:  env("ASSISTANT_MODEL_URL", "http://ollama:11434"),
		ModelName: env("ASSISTANT_MODEL_NAME", "qwen3:4b-instruct-2507-q4_K_M"),
		Location:  location,
	}
	app := platform.App{Store: store, Backend: backend}
	brokerURL := url.URL{Scheme: "amqp", Host: net.JoinHostPort(env("RABBITMQ_HOST", "rabbitmq"), "5672"), User: url.UserPassword(os.Getenv("RABBITMQ_USER"), os.Getenv("RABBITMQ_PASSWORD")), Path: "/"}
	broker := platform.Broker{URL: brokerURL.String()}
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		go broker.Relay(ctx, store)
		go broker.Consume(ctx, "execute", app.Process)
		broker.Consume(ctx, "interpret", app.Process)
		return nil
	}
	server := &http.Server{Addr: ":8080", Handler: app.Handler(), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 16 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(timeout)
	}()
	if err = server.ListenAndServe(); errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
