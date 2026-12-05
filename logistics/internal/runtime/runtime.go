package runtime

import (
	"errors"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/logistics/internal/broker"
	"rtk-hackaton/logistics/internal/inventoryrpc"
	"rtk-hackaton/logistics/internal/jobs"
	"rtk-hackaton/logistics/internal/jobstore"
)

type Dependencies struct {
	Service jobs.Service
	Store   jobstore.Store
	Queue   *broker.Queue
	redis   *redis.Client
	grpc    *grpc.ClientConn
}

func Open() (*Dependencies, error) {
	ttl, err := time.ParseDuration(Env("PLAN_TTL", "15m"))
	if err != nil || ttl < time.Second || ttl > 24*time.Hour {
		return nil, errors.New("invalid PLAN_TTL")
	}
	brokerURL := os.Getenv("RABBITMQ_URL")
	if brokerURL == "" {
		brokerURL = (&url.URL{
			Scheme: "amqp",
			User:   url.UserPassword(Env("RABBITMQ_USER", "guest"), Env("RABBITMQ_PASSWORD", "guest")),
			Host:   net.JoinHostPort(Env("RABBITMQ_HOST", "localhost"), Env("RABBITMQ_PORT", "5672")),
		}).String()
	}
	queue := broker.New(brokerURL, Env("RABBITMQ_QUEUE", "logistics.plan.requested.v1"))
	grpcClient, err := grpc.NewClient(
		Env("INVENTORY_GRPC_TARGET", "localhost:9090"),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDisableServiceConfig(),
	)
	if err != nil {
		return nil, errors.New("invalid gRPC target")
	}
	redisClient := redis.NewClient(&redis.Options{
		Addr:        Env("REDIS_ADDR", "localhost:6379"),
		Password:    os.Getenv("REDIS_PASSWORD"),
		DialTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second,
		ContextTimeoutEnabled: true, MaxRetries: 1,
	})
	store := jobstore.Store{Client: redisClient}
	service := jobs.Service{
		Store: store, Publisher: queue, Inventory: inventoryrpc.Client{RPC: inventoryv1.NewInventoryServiceClient(grpcClient)}, PlanTTL: ttl,
	}
	return &Dependencies{service, store, queue, redisClient, grpcClient}, nil
}

func (d *Dependencies) Close() {
	_ = d.redis.Close()
	_ = d.grpc.Close()
}

func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
