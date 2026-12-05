package grpcapi

import (
	"context"
	"errors"
	"maps"
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/reservation"
)

type Server struct {
	inventoryv1.UnimplementedInventoryServiceServer
	service *inventory.Service
}

func New(service *inventory.Service) *Server {
	return &Server{service: service}
}

func (s *Server) GetPlanningSnapshot(ctx context.Context, request *inventoryv1.GetPlanningSnapshotRequest) (*inventoryv1.PlanningSnapshot, error) {
	if request.GetDatasetId() == "" || request.GetRequestId() == "" {
		return nil, status.Error(codes.InvalidArgument, "dataset_id and request_id are required")
	}
	state, err := s.service.State(ctx)
	if errors.Is(err, inventory.ErrNoDataset) {
		return nil, status.Error(codes.NotFound, "dataset not found")
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "inventory unavailable")
	}
	if request.GetDatasetId() != state.DatasetID {
		return nil, status.Error(codes.NotFound, "dataset not found")
	}
	result := &inventoryv1.PlanningSnapshot{
		DatasetId: state.DatasetID, Version: state.Version, RequestId: request.GetRequestId(),
		Warehouses: []*inventoryv1.Warehouse{{Id: inventory.DefaultWarehouse, Name: "Основной склад"}},
	}
	found := false
	for _, entry := range state.Dataset.Requests {
		if entry.ID == request.GetRequestId() {
			if entry.Status != reservation.Waiting {
				return nil, status.Error(codes.FailedPrecondition, "request is not waiting")
			}
			found = true
		}
		if entry.Status != reservation.Waiting {
			continue
		}
		waiting := &inventoryv1.PlanningRequest{Id: entry.ID, WarehouseId: inventory.DefaultWarehouse, Priority: int32(entry.Priority)}
		for _, sku := range slices.Sorted(maps.Keys(entry.Items)) {
			waiting.Items = append(waiting.Items, &inventoryv1.ItemQuantity{Sku: sku, Quantity: entry.Items[sku]})
		}
		result.WaitingRequests = append(result.WaitingRequests, waiting)
	}
	if !found {
		return nil, status.Error(codes.NotFound, "request not found")
	}
	for _, sku := range slices.Sorted(maps.Keys(state.Dataset.Free)) {
		result.FreeStock = append(result.FreeStock, &inventoryv1.StockItem{
			WarehouseId: inventory.DefaultWarehouse, Sku: sku, Free: state.Dataset.Free[sku],
		})
	}
	return result, nil
}
