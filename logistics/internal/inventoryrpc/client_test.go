package inventoryrpc

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/logistics/internal/jobs"
)

func TestDispatchRetriesTransientErrorWithSamePlan(t *testing.T) {
	stub := &dispatchStub{errs: []error{status.Error(codes.DeadlineExceeded, "temporary timeout")}}
	client := Client{RPC: stub}
	result, err := client.Dispatch(context.Background(), jobs.StoredPlan{Plan: jobs.Plan{ID: "test-plan"}}, "trace")
	if err != nil || len(result.Shipments) != 1 {
		t.Fatalf("dispatch = %+v, %v", result, err)
	}
	if len(stub.requests) != 2 || stub.requests[0].PlanId != "test-plan" || !proto.Equal(stub.requests[0], stub.requests[1]) {
		t.Fatalf("unexpected requests: %+v", stub.requests)
	}
}

func TestDispatchDoesNotRetryRejectedPlan(t *testing.T) {
	stub := &dispatchStub{errs: []error{status.Error(codes.FailedPrecondition, "STALE_PLAN")}}
	client := Client{RPC: stub}
	_, err := client.Dispatch(context.Background(), jobs.StoredPlan{Plan: jobs.Plan{ID: "test-plan"}}, "trace")
	if !errors.Is(err, jobs.ErrStale) || len(stub.requests) != 1 {
		t.Fatalf("dispatch = %v, calls = %d", err, len(stub.requests))
	}
}

type dispatchStub struct {
	inventoryv1.InventoryServiceClient
	errs     []error
	requests []*inventoryv1.DispatchPlanRequest
}

func (s *dispatchStub) DispatchPlan(_ context.Context, request *inventoryv1.DispatchPlanRequest, _ ...grpc.CallOption) (*inventoryv1.DispatchResult, error) {
	s.requests = append(s.requests, request)
	if len(s.requests) <= len(s.errs) {
		return nil, s.errs[len(s.requests)-1]
	}
	return &inventoryv1.DispatchResult{Shipments: []*inventoryv1.Shipment{{Id: "shipment", PlanId: request.PlanId}}}, nil
}
