package inventoryrpc

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/logistics/internal/jobs"
	"rtk-hackaton/logistics/internal/planner"
)

type Client struct {
	RPC inventoryv1.InventoryServiceClient
}

func (c Client) Snapshot(ctx context.Context, event jobs.Event) (planner.Snapshot, error) {
	ctx, cancel := callContext(ctx, event.TraceID)
	defer cancel()
	response, err := c.RPC.GetPlanningSnapshot(ctx, &inventoryv1.GetPlanningSnapshotRequest{DatasetId: event.DatasetID, RequestId: event.RequestID})
	if err != nil {
		return planner.Snapshot{}, problem(err, false)
	}
	result := planner.Snapshot{DatasetID: response.GetDatasetId(), Version: response.GetVersion(), RequestID: response.GetRequestId()}
	for _, warehouse := range response.GetWarehouses() {
		result.Warehouses = append(result.Warehouses, warehouse.GetId())
	}
	for _, stock := range response.GetFreeStock() {
		result.Stock = append(result.Stock, planner.Stock{Warehouse: stock.GetWarehouseId(), Item: planner.Item{SKU: stock.GetSku(), Quantity: stock.GetFree()}})
	}
	for _, request := range response.GetWaitingRequests() {
		result.Requests = append(result.Requests, planner.Request{ID: request.GetId(), Warehouse: request.GetWarehouseId(), Priority: int(request.GetPriority()), Items: readItems(request.GetItems())})
	}
	for _, route := range response.GetRoutes() {
		result.Routes = append(result.Routes, planner.Route{From: route.GetFromWarehouseId(), To: route.GetToWarehouseId(), Cost: route.GetCostPerUnitKopecks(), Duration: route.GetDurationMinutes()})
	}
	return result, nil
}

func (c Client) Dispatch(ctx context.Context, plan jobs.StoredPlan, traceID string) (jobs.DispatchResult, error) {
	request := &inventoryv1.DispatchPlanRequest{
		PlanId: plan.ID, DatasetId: plan.DatasetID, Version: plan.Version, RequestId: plan.RequestID,
		ExpiresAt: timestamppb.New(plan.ExpiresAt), LocalHolds: writeItems(plan.LocalHolds),
	}
	for _, transfer := range plan.Transfers {
		request.Transfers = append(request.Transfers, &inventoryv1.Transfer{
			FromWarehouseId: transfer.From, ToWarehouseId: transfer.To, PathWarehouseIds: transfer.Path,
			Items: writeItems(transfer.Items), CostKopecks: transfer.Cost, DurationMinutes: transfer.Duration,
		})
	}
	for attempt := 0; attempt < 2; attempt++ {
		call, cancel := callContext(ctx, traceID)
		response, err := c.RPC.DispatchPlan(call, request, grpc.WaitForReady(true))
		cancel()
		if err == nil {
			return readDispatch(response), nil
		}
		code := status.Code(err)
		if code != codes.Unavailable && code != codes.DeadlineExceeded {
			return jobs.DispatchResult{}, problem(err, true)
		}
		slog.WarnContext(ctx, "inventory dispatch RPC failed", "request_id", traceID, "plan_id", plan.ID, "attempt", attempt+1, "grpc_code", code)
		if ctx.Err() != nil {
			break
		}
	}
	return jobs.DispatchResult{}, jobs.ErrUnavailable
}

func (c Client) FindDispatch(ctx context.Context, planID, traceID string) (jobs.DispatchResult, error) {
	ctx, cancel := callContext(ctx, traceID)
	defer cancel()
	response, err := c.RPC.GetDispatchByPlanID(ctx, &inventoryv1.GetDispatchByPlanIDRequest{PlanId: planID}, grpc.WaitForReady(true))
	if status.Code(err) == codes.NotFound {
		return jobs.DispatchResult{}, jobs.ErrDispatchNotFound
	}
	if err != nil {
		return jobs.DispatchResult{}, problem(err, true)
	}
	return readDispatch(response), nil
}

func callContext(ctx context.Context, traceID string) (context.Context, context.CancelFunc) {
	if jobs.ValidID(traceID) && strings.IndexFunc(traceID, func(r rune) bool { return r < 32 || r > 126 }) == -1 {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", traceID)
	}
	return context.WithTimeout(ctx, 3*time.Second)
}

func problem(err error, dispatch bool) error {
	response := status.Convert(err)
	reason := response.Message()
	for _, detail := range response.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok {
			reason = info.GetReason()
			break
		}
	}
	switch reason {
	case "PLAN_EXPIRED":
		return jobs.ErrExpired
	case "STALE_PLAN":
		return jobs.ErrStale
	case "REQUEST_NOT_WAITING":
		if dispatch {
			return jobs.ErrStale
		}
		return jobs.ErrNotWaiting
	}
	switch response.Code() {
	case codes.NotFound:
		if dispatch {
			return jobs.ErrStale
		}
		return jobs.ErrInventoryNotFound
	case codes.FailedPrecondition, codes.Aborted:
		if dispatch {
			return jobs.ErrStale
		}
		return jobs.ErrNotWaiting
	case codes.InvalidArgument:
		return jobs.ErrInvalid
	default:
		return jobs.ErrUnavailable
	}
}

func readItems(items []*inventoryv1.ItemQuantity) []planner.Item {
	result := make([]planner.Item, 0, len(items))
	for _, item := range items {
		result = append(result, planner.Item{SKU: item.GetSku(), Quantity: item.GetQuantity()})
	}
	return result
}

func writeItems(items []planner.Item) []*inventoryv1.ItemQuantity {
	result := make([]*inventoryv1.ItemQuantity, 0, len(items))
	for _, item := range items {
		result = append(result, &inventoryv1.ItemQuantity{Sku: item.SKU, Quantity: item.Quantity})
	}
	return result
}

func readDispatch(response *inventoryv1.DispatchResult) jobs.DispatchResult {
	result := jobs.DispatchResult{Version: response.GetVersion(), Shipments: []jobs.Shipment{}}
	for _, shipment := range response.GetShipments() {
		result.Shipments = append(result.Shipments, jobs.Shipment{
			ID: shipment.GetId(), PlanID: shipment.GetPlanId(), RequestID: shipment.GetRequestId(),
			From: shipment.GetFromWarehouseId(), To: shipment.GetToWarehouseId(), Path: shipment.GetPathWarehouseIds(),
			Items: readItems(shipment.GetItems()), Cost: shipment.GetCostKopecks(), ExpectedArrival: shipment.GetExpectedArrivalAt().AsTime(), Status: shipment.GetStatus(),
		})
	}
	return result
}
