package grpcapi

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
)

type Health struct {
	healthv1.UnimplementedHealthServer
	Ping func(context.Context) error
}

func (h Health) Check(ctx context.Context, request *healthv1.HealthCheckRequest) (*healthv1.HealthCheckResponse, error) {
	if name := request.GetService(); name != "" && name != inventoryv1.InventoryService_ServiceDesc.ServiceName {
		return nil, status.Error(codes.NotFound, "unknown service")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	state := healthv1.HealthCheckResponse_SERVING
	if h.Ping(ctx) != nil {
		state = healthv1.HealthCheckResponse_NOT_SERVING
	}
	return &healthv1.HealthCheckResponse{Status: state}, nil
}
