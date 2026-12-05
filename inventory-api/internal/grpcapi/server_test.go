package grpcapi

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/reservation"
)

func TestPlanningSnapshotOverGRPC(t *testing.T) {
	dataset, err := reservation.New(map[string]int64{"X": 1}, []reservation.Request{
		{ID: "R1", Priority: 1, Items: map[string]int64{"X": 1}},
		{ID: "R2", Priority: 2, Items: map[string]int64{"X": 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	service := inventory.New(snapshots{state: inventory.State{DatasetID: "d", Version: "3", Dataset: dataset}})
	server := grpc.NewServer()
	inventoryv1.RegisterInventoryServiceServer(server, New(service))
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	defer listener.Close()

	conn, err := grpc.NewClient("passthrough:///inventory", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := inventoryv1.NewInventoryServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, err := client.GetPlanningSnapshot(ctx, &inventoryv1.GetPlanningSnapshotRequest{DatasetId: "d", RequestId: "R2"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "3" || len(got.WaitingRequests) != 1 || got.WaitingRequests[0].Id != "R2" ||
		len(got.FreeStock) != 1 || got.FreeStock[0].Free != 0 {
		t.Fatalf("unexpected snapshot: %v", got)
	}
	_, err = client.GetPlanningSnapshot(ctx, &inventoryv1.GetPlanningSnapshotRequest{DatasetId: "d", RequestId: "R1"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected FailedPrecondition for a reserved request, received %v", err)
	}
}

type snapshots struct {
	state inventory.State
}

func (s snapshots) Read(context.Context) (inventory.State, error) {
	return s.state, nil
}

func (snapshots) Update(context.Context, func(inventory.State) (inventory.State, error)) (inventory.State, error) {
	return inventory.State{}, errors.New("unexpected write during snapshot")
}
