package grpcapi

import (
	"context"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/inventory-api/internal/inventory"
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
	state, err := s.service.WithContext(ctx).Snapshot(request.GetDatasetId(), request.GetRequestId())
	if err != nil {
		return nil, rpcError(err)
	}
	result := &inventoryv1.PlanningSnapshot{DatasetId: state.DatasetID, Version: state.Version, RequestId: state.RequestID}
	for _, warehouse := range state.Warehouses {
		result.Warehouses = append(result.Warehouses, &inventoryv1.Warehouse{Id: warehouse.ID, Name: warehouse.Name})
	}
	for _, entry := range state.FreeStock {
		result.FreeStock = append(result.FreeStock, &inventoryv1.StockItem{WarehouseId: entry.WarehouseID, Sku: entry.SKU, Free: entry.Free()})
	}
	for _, entry := range state.WaitingRequests {
		result.WaitingRequests = append(result.WaitingRequests, &inventoryv1.PlanningRequest{
			Id: entry.ID, WarehouseId: entry.WarehouseID, Priority: entry.Priority, Items: writeItems(entry.Items),
		})
	}
	for _, route := range state.Routes {
		result.Routes = append(result.Routes, &inventoryv1.Route{FromWarehouseId: route.FromWarehouseID,
			ToWarehouseId: route.ToWarehouseID, CostPerUnitKopecks: route.CostPerUnitKopecks, DurationMinutes: route.DurationMinutes})
	}
	return result, nil
}

func (s *Server) DispatchPlan(ctx context.Context, request *inventoryv1.DispatchPlanRequest) (*inventoryv1.DispatchResult, error) {
	if request == nil || request.GetPlanId() == "" {
		return nil, status.Error(codes.InvalidArgument, "plan_id is required")
	}
	service := s.service.WithContext(ctx)
	existing, err := service.DispatchByPlanID(request.GetPlanId())
	if err == nil {
		return dispatchResponse(existing), nil
	}
	if inventory.CodeOf(err) != inventory.CodeNotFound {
		return nil, rpcError(err)
	}
	if err := request.GetExpiresAt().CheckValid(); err != nil {
		return nil, status.Error(codes.InvalidArgument, "expires_at is invalid")
	}
	plan := inventory.DispatchPlan{PlanID: request.PlanId, DatasetID: request.DatasetId, Version: request.Version,
		RequestID: request.RequestId, ExpiresAt: request.ExpiresAt.AsTime(), LocalHolds: readItems(request.LocalHolds)}
	for _, transfer := range request.Transfers {
		plan.Transfers = append(plan.Transfers, inventory.Transfer{
			FromWarehouseID: transfer.GetFromWarehouseId(), ToWarehouseID: transfer.GetToWarehouseId(),
			PathWarehouseIDs: transfer.GetPathWarehouseIds(), Items: readItems(transfer.GetItems()),
			CostKopecks: transfer.GetCostKopecks(), DurationMinutes: transfer.GetDurationMinutes(),
		})
	}
	result, err := service.Dispatch(plan)
	if err != nil {
		return nil, rpcError(err)
	}
	return dispatchResponse(result), nil
}

func (s *Server) GetDispatchByPlanID(ctx context.Context, request *inventoryv1.GetDispatchByPlanIDRequest) (*inventoryv1.DispatchResult, error) {
	if request.GetPlanId() == "" {
		return nil, status.Error(codes.InvalidArgument, "plan_id is required")
	}
	result, err := s.service.WithContext(ctx).DispatchByPlanID(request.GetPlanId())
	if err != nil {
		return nil, rpcError(err)
	}
	return dispatchResponse(result), nil
}

func readItems(items []*inventoryv1.ItemQuantity) []inventory.ItemQuantity {
	result := make([]inventory.ItemQuantity, 0, len(items))
	for _, item := range items {
		result = append(result, inventory.ItemQuantity{SKU: item.GetSku(), Quantity: item.GetQuantity()})
	}
	return result
}

func writeItems(items []inventory.ItemQuantity) []*inventoryv1.ItemQuantity {
	result := make([]*inventoryv1.ItemQuantity, 0, len(items))
	for _, item := range items {
		result = append(result, &inventoryv1.ItemQuantity{Sku: item.SKU, Quantity: item.Quantity})
	}
	return result
}

func dispatchResponse(result inventory.DispatchResult) *inventoryv1.DispatchResult {
	response := &inventoryv1.DispatchResult{Version: result.Version}
	for _, shipment := range result.Shipments {
		response.Shipments = append(response.Shipments, &inventoryv1.Shipment{
			Id: shipment.ID, PlanId: shipment.PlanID, RequestId: shipment.RequestID,
			FromWarehouseId: shipment.FromWarehouseID, ToWarehouseId: shipment.ToWarehouseID,
			PathWarehouseIds: shipment.PathWarehouseIDs, Items: writeItems(shipment.Items),
			CostKopecks: shipment.CostKopecks, ExpectedArrivalAt: timestamppb.New(shipment.ExpectedArrivalAt), Status: string(shipment.Status),
		})
	}
	return response
}

func rpcError(err error) error {
	code := codes.Internal
	reason := inventory.CodeOf(err)
	switch reason {
	case inventory.CodeNotFound, inventory.CodeRequestNotFound, inventory.CodeWarehouseNotFound, inventory.CodeShipmentNotFound:
		code = codes.NotFound
	case inventory.CodeValidationFailed, inventory.CodeInvalidPlan:
		code = codes.InvalidArgument
	case inventory.CodeStalePlan, inventory.CodePlanExpired, inventory.CodeRequestNotWaiting, inventory.CodeConflict:
		code = codes.FailedPrecondition
	case inventory.CodeDependencyUnavailable:
		code = codes.Unavailable
	}
	if ctxStatus := status.FromContextError(err); ctxStatus.Code() != codes.Unknown {
		return ctxStatus.Err()
	}
	response := status.New(code, inventory.MessageOf(err))
	if withReason, detailErr := response.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: "inventory"}); detailErr == nil {
		return withReason.Err()
	}
	return response.Err()
}
