package runtime_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/logistics/internal/broker"
	"rtk-hackaton/logistics/internal/httpapi"
	"rtk-hackaton/logistics/internal/inventoryrpc"
	"rtk-hackaton/logistics/internal/jobs"
	"rtk-hackaton/logistics/internal/jobstore"
)

func TestLogisticsRoundTrip(t *testing.T) {
	redisAddr, rabbitURL := os.Getenv("TEST_REDIS_ADDR"), os.Getenv("TEST_RABBITMQ_URL")
	if redisAddr == "" || rabbitURL == "" {
		t.Skip("requires disposable Redis and RabbitMQ")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	inventory := new(inventoryServer)
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	inventoryv1.RegisterInventoryServiceServer(grpcServer, inventory)
	go func() { _ = grpcServer.Serve(listener) }()
	defer grpcServer.Stop()
	conn, err := grpc.NewClient("passthrough:///inventory", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	redisClient := redis.NewClient(&redis.Options{Addr: redisAddr, ContextTimeoutEnabled: true})
	defer redisClient.Close()
	store := jobstore.Store{Client: redisClient}
	queue := broker.New(rabbitURL, "logistics.plan.requested.v1.integration."+rand.Text())
	service := jobs.Service{Store: store, Publisher: queue, Inventory: inventoryrpc.Client{RPC: inventoryv1.NewInventoryServiceClient(conn)}, PlanTTL: time.Minute}
	done := make(chan struct{})
	go func() { defer close(done); queue.Run(ctx, service.Process) }()
	defer func() { cancel(); <-done }()
	handler := httpapi.NewHandler(service, store, func(ctx context.Context) error { return redisClient.Ping(ctx).Err() })

	var state jobs.State
	dataset := "test-" + rand.Text()
	input := `{"datasetId":"` + dataset + `","requestId":"R101","expectedVersion":"11"}`
	call(t, handler, http.MethodPost, "/api/logistics/jobs", input, http.StatusAccepted, &state)
	if state.ID == "" || state.Status != jobs.Queued {
		t.Fatalf("queued response: %+v", state)
	}
	path := "/api/logistics/jobs/" + state.ID
	for state.Status != jobs.Completed {
		select {
		case <-ctx.Done():
			t.Fatalf("job did not finish: %+v", state)
		case <-time.After(100 * time.Millisecond):
		}
		call(t, handler, http.MethodGet, path, "", http.StatusOK, &state)
		if state.Status == jobs.Failed {
			t.Fatalf("job failed: %+v", state.Error)
		}
	}
	if len(state.Plans) != 1 || state.Plans[0].TotalCost != 250 {
		t.Fatalf("plans: %+v", state.Plans)
	}
	planID := state.Plans[0].ID
	if err = service.Process(ctx, jobs.Event{JobID: state.ID, DatasetID: dataset, RequestID: "R101", RequestedAt: time.Now(), TraceID: "duplicate"}); err != nil {
		t.Fatal(err)
	}
	if inventory.snapshots.Load() != 1 {
		t.Fatal("duplicate delivery recalculated the plan")
	}
	var same jobs.State
	call(t, handler, http.MethodPost, "/api/logistics/jobs", input, http.StatusAccepted, &same)
	if same.ID != state.ID || same.Status != jobs.Completed {
		t.Fatalf("repeated submit = %+v, want completed job %s", same, state.ID)
	}
	dispatchPath := "/api/logistics/plans/" + planID + "/dispatch"
	call(t, handler, http.MethodPost, dispatchPath+"?requestId=R102", "", http.StatusConflict, nil)
	if inventory.dispatched.Load() != nil {
		t.Fatal("wrong request dispatched the plan")
	}
	var result jobs.DispatchResult
	call(t, handler, http.MethodPost, dispatchPath+"?requestId=R101", "", http.StatusOK, &result)
	if result.Version != "12" || len(result.Shipments) != 1 {
		t.Fatalf("dispatch response: %+v", result)
	}
	if err = redisClient.Del(ctx, "logistics:plan:"+planID).Err(); err != nil {
		t.Fatal(err)
	}
	call(t, handler, http.MethodPost, dispatchPath+"?requestId=R102", "", http.StatusConflict, nil)
	call(t, handler, http.MethodPost, dispatchPath+"?requestId=R101", "", http.StatusOK, &result)
	if result.Version != "12" || len(result.Shipments) != 1 {
		t.Fatalf("dispatch retry: %+v", result)
	}
	call(t, handler, http.MethodPost, "/api/logistics/plans/unknown/dispatch", "", http.StatusGone, nil)
}

func TestRetryExhaustionSetsTerminalStatus(t *testing.T) {
	redisAddr, rabbitURL := os.Getenv("TEST_REDIS_ADDR"), os.Getenv("TEST_RABBITMQ_URL")
	if redisAddr == "" || rabbitURL == "" {
		t.Skip("requires disposable Redis and RabbitMQ")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	redisClient := redis.NewClient(&redis.Options{Addr: redisAddr, ContextTimeoutEnabled: true})
	defer redisClient.Close()
	store := jobstore.Store{Client: redisClient}
	queue := broker.New(rabbitURL, "logistics.retry.integration."+rand.Text())
	service := jobs.Service{Store: store, Publisher: queue, PlanTTL: time.Minute}
	var attempts atomic.Int32
	workerDone, failuresDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(workerDone)
		queue.Run(ctx, func(context.Context, jobs.Event) error {
			attempts.Add(1)
			return errors.New("test dependency failure")
		})
	}()
	go func() {
		defer close(failuresDone)
		queue.RunFailures(ctx, service.Fail)
	}()
	defer func() {
		cancel()
		<-workerDone
		<-failuresDone
	}()

	state, err := service.Submit(ctx, "dataset", "request", "1", "trace")
	if err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("job did not reach failed: %+v, %d attempts", state, attempts.Load())
		case <-ticker.C:
			state, err = store.Job(ctx, state.ID)
			if err != nil {
				t.Fatal(err)
			}
			if state.Status == jobs.Failed {
				if state.Error == nil || state.Error.Code != "PROCESSING_FAILED" || attempts.Load() != 5 {
					t.Fatalf("terminal job = %+v, %d attempts", state, attempts.Load())
				}
				return
			}
		}
	}
}

func TestConcurrentSubmissionsShareJob(t *testing.T) {
	redisAddr, rabbitURL := os.Getenv("TEST_REDIS_ADDR"), os.Getenv("TEST_RABBITMQ_URL")
	if redisAddr == "" || rabbitURL == "" {
		t.Skip("requires disposable Redis and RabbitMQ")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := redis.NewClient(&redis.Options{Addr: redisAddr, ContextTimeoutEnabled: true})
	defer client.Close()
	queue := broker.New(rabbitURL, "logistics.dedup.integration."+rand.Text())
	service := jobs.Service{Store: jobstore.Store{Client: client}, Publisher: queue}
	dataset := rand.Text()
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 12)
	var callers sync.WaitGroup
	for range cap(results) {
		callers.Add(1)
		go func() {
			defer callers.Done()
			state, err := service.Submit(ctx, dataset, "R101", "1", rand.Text())
			results <- result{state.ID, err}
		}()
	}
	callers.Wait()
	close(results)
	var id string
	for actual := range results {
		if actual.err != nil || actual.id == "" || (id != "" && actual.id != id) {
			t.Fatalf("got %+v, expected id %q", actual, id)
		}
		id = actual.id
	}
	next, err := service.Submit(ctx, dataset, "R101", "2", rand.Text())
	if err != nil || next.ID == "" || next.ID == id {
		t.Fatalf("new version result = %+v, %v", next, err)
	}
}

func call(t *testing.T, handler http.Handler, method, path, body string, want int, out any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", "trace")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != want {
		t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body)
	}
	if out != nil {
		if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

type inventoryServer struct {
	inventoryv1.UnimplementedInventoryServiceServer
	snapshots  atomic.Int32
	dispatched atomic.Pointer[inventoryv1.DispatchPlanRequest]
}

func (s *inventoryServer) GetPlanningSnapshot(_ context.Context, r *inventoryv1.GetPlanningSnapshotRequest) (*inventoryv1.PlanningSnapshot, error) {
	s.snapshots.Add(1)
	return &inventoryv1.PlanningSnapshot{
		DatasetId: r.GetDatasetId(), RequestId: r.GetRequestId(), Version: "11",
		Warehouses:      []*inventoryv1.Warehouse{{Id: "A"}, {Id: "B"}},
		FreeStock:       []*inventoryv1.StockItem{{WarehouseId: "A", Sku: "CORD", Free: 1}, {WarehouseId: "B", Sku: "CORD", Free: 2}},
		WaitingRequests: []*inventoryv1.PlanningRequest{{Id: "R101", WarehouseId: "A", Priority: 1, Items: []*inventoryv1.ItemQuantity{{Sku: "CORD", Quantity: 3}}}},
		Routes:          []*inventoryv1.Route{{FromWarehouseId: "B", ToWarehouseId: "A", CostPerUnitKopecks: 125, DurationMinutes: 15}},
	}, nil
}

func (s *inventoryServer) DispatchPlan(_ context.Context, r *inventoryv1.DispatchPlanRequest) (*inventoryv1.DispatchResult, error) {
	if !strings.HasPrefix(r.GetDatasetId(), "test-") || r.GetVersion() != "11" || r.GetRequestId() != "R101" ||
		len(r.GetLocalHolds()) != 1 || r.GetLocalHolds()[0].GetQuantity() != 1 || len(r.GetTransfers()) != 1 ||
		r.GetTransfers()[0].GetCostKopecks() != 250 || r.GetExpiresAt().CheckValid() != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid plan")
	}
	s.dispatched.Store(r)
	return testDispatch(r.GetPlanId()), nil
}

func (s *inventoryServer) GetDispatchByPlanID(_ context.Context, r *inventoryv1.GetDispatchByPlanIDRequest) (*inventoryv1.DispatchResult, error) {
	if s.dispatched.Load().GetPlanId() != r.GetPlanId() {
		return nil, status.Error(codes.NotFound, "unknown dispatch")
	}
	return testDispatch(r.GetPlanId()), nil
}

func testDispatch(id string) *inventoryv1.DispatchResult {
	return &inventoryv1.DispatchResult{Version: "12", Shipments: []*inventoryv1.Shipment{{Id: "shipment", PlanId: id, RequestId: "R101", Status: "in_transit"}}}
}
