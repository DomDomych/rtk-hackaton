package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"
	inventoryv1 "rtk-hackaton/contracts/inventory/v1"
	"rtk-hackaton/inventory-api/internal/fileformat"
	"rtk-hackaton/inventory-api/internal/grpcapi"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/inventory-api/internal/postgres"
	"rtk-hackaton/reservation"
)

func TestDemoScenario(t *testing.T) {
	store := inventory.NewStore()
	checkDemo(t, NewHandler(inventory.NewService(store)))
}

func TestOverflowLeavesStockUnchanged(t *testing.T) {
	service := inventory.NewService(inventory.NewStore())
	handler := NewHandler(service)
	input := []byte(`{"stock":{"A":9223372036854775807,"B":2},"requests":[]}`)
	request := httptest.NewRequest("POST", "/api/inventory/import", bytes.NewReader(input))
	request.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	expectCode(t, response, http.StatusUnsupportedMediaType)

	imported := call(handler, "POST", "/import", input)
	expectCode(t, imported, http.StatusOK)
	before := call(handler, "GET", "/state", nil).Body.String()
	state := decode[stateViewDTO](t, imported)
	payload, err := json.Marshal(map[string]any{
		"expectedVersion": state.Version,
		"items":           []itemDTO{{SKU: "B", Quantity: 1}, {SKU: "A", Quantity: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	expectCode(t, call(handler, "POST", "/warehouses/default/stock-receipts", payload), http.StatusUnprocessableEntity)
	if after := call(handler, "GET", "/state", nil).Body.String(); after != before {
		t.Fatal("failed receipt changed inventory or version")
	}
	unsupported := call(handler, "POST", "/export", nil)
	expectCode(t, unsupported, http.StatusMethodNotAllowed)
	if allow := unsupported.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("missing allowed methods: %q", allow)
	}
}

func TestPostgresDemoScenario(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	connection, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close(ctx)
	schema := pgx.Identifier{"test_inventory_" + strings.ToLower(rand.Text())}.Sanitize()
	if _, err := connection.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer connection.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	isolated, err := url.Parse(dsn)
	if err != nil || isolated.Scheme == "" {
		t.Fatal("TEST_DATABASE_URL must be a URL")
	}
	query := isolated.Query()
	query.Set("search_path", strings.Trim(schema, `"`))
	isolated.RawQuery = query.Encode()
	store, err := postgres.Open(ctx, isolated.String())
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer store.Close()
		checkDemo(t, NewHandler(inventory.NewService(inventory.NewPersistentStore(store)), store.Ping))
	}()

	reopened, err := postgres.Open(ctx, isolated.String())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state, err := inventory.NewService(inventory.NewPersistentStore(reopened)).StateView()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Requests) != 4 || state.Requests[0].CreatedAt.IsZero() || state.Version != "2" || len(state.Stock) != 3 || state.Stock[2].SKU != "ONT" || state.Stock[2].Free() != 1 {
		t.Fatalf("state did not persist: %+v", state)
	}
	service := inventory.NewService(inventory.NewPersistentStore(reopened))
	handler := NewHandler(service, reopened.Ping)
	multi, err := os.ReadFile("../../../logistics/testdata/multi-warehouse-demo.json")
	if err != nil {
		t.Fatal(err)
	}
	response := call(handler, "POST", "/multi/import", multi)
	expectCode(t, response, 200)
	loaded := decode[stateViewDTO](t, response)
	rpc := grpcapi.New(service)
	snapshot, err := rpc.GetPlanningSnapshot(ctx, &inventoryv1.GetPlanningSnapshotRequest{DatasetId: loaded.DatasetID, RequestId: "MA101"})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Routes) != 4 {
		t.Fatalf("expected 4 routes, got %v", snapshot.Routes)
	}
	plan := &inventoryv1.DispatchPlanRequest{
		PlanId: "merge-test-plan", DatasetId: loaded.DatasetID, Version: loaded.Version, RequestId: "MA101",
		ExpiresAt:  timestamppb.New(time.Now().Add(time.Minute)),
		LocalHolds: []*inventoryv1.ItemQuantity{{Sku: "CORD", Quantity: 2}},
		Transfers: []*inventoryv1.Transfer{
			{FromWarehouseId: "B", ToWarehouseId: "A", PathWarehouseIds: []string{"B", "T", "A"}, Items: []*inventoryv1.ItemQuantity{{Sku: "ONT", Quantity: 2}}, CostKopecks: 100, DurationMinutes: 40},
			{FromWarehouseId: "C", ToWarehouseId: "A", PathWarehouseIds: []string{"C", "A"}, Items: []*inventoryv1.ItemQuantity{{Sku: "CORD", Quantity: 2}}, CostKopecks: 80, DurationMinutes: 15},
		},
	}
	dispatched, err := rpc.DispatchPlan(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(dispatched.Shipments) != 2 {
		t.Fatalf("expected two shipments, got %v", dispatched.Shipments)
	}
	for _, entry := range dispatched.Shipments {
		expectCode(t, call(handler, "POST", "/shipments/"+entry.Id+"/receive", nil), 200)
	}
	expectCode(t, call(handler, "POST", "/shipments/"+dispatched.Shipments[0].Id+"/receive", nil), 200)
	final := decode[stateViewDTO](t, call(handler, "GET", "/state", nil))
	var request requestDTO
	var cord stockDTO
	for _, entry := range final.Requests {
		if entry.ID == "MA101" {
			request = entry
		}
	}
	for _, entry := range final.Stock {
		if entry.WarehouseID == "A" && entry.SKU == "CORD" {
			cord = entry
		}
	}
	if len(final.Requests) != len(state.Requests)+1 || request.Status != "reserved" ||
		cord.OnHand != 4 || cord.Reserved != 4 || cord.Held != 0 {
		t.Fatalf("unexpected state after receiving both shipments: %+v", final)
	}
	replayed, err := rpc.DispatchPlan(ctx, plan)
	if err != nil || len(replayed.Shipments) != 2 || replayed.Shipments[0].Id != dispatched.Shipments[0].Id {
		t.Fatalf("dispatch replay: %v, %v", replayed, err)
	}
}

func checkDemo(t *testing.T, handler http.Handler) {
	t.Helper()
	data, err := os.ReadFile("testdata/demo.json")
	if err != nil {
		t.Fatal(err)
	}
	imported := call(handler, "POST", "/import", data)
	expectCode(t, imported, 200)
	var state stateViewDTO
	if err := json.Unmarshal(imported.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}

	firstImport := state.ImportReport
	if firstImport == nil || !firstImport.Changed || firstImport.AddedRequests != 4 || firstImport.AddedWarehouses != 1 {
		t.Fatalf("отчёт первого импорта: %+v", firstImport)
	}
	repeated := call(handler, "POST", "/import", data)
	expectCode(t, repeated, 200)
	again := decode[stateViewDTO](t, repeated)
	if again.Version != state.Version || again.ImportReport == nil || again.ImportReport.Changed ||
		len(again.ImportReport.SkippedRequestIDs) != 4 {
		t.Fatalf("отчёт повторного импорта: %+v", again.ImportReport)
	}
	before := call(handler, "GET", "/export", nil)
	expectCode(t, before, 200)
	if !strings.Contains(before.Body.String(), "\n    \"CORD\": 2") {
		t.Fatalf("export lacks indentation: %s", before.Body)
	}
	scoped := call(handler, "GET", "/export?warehouseId=default", nil)
	expectCode(t, scoped, 200)
	if !bytes.Equal(before.Body.Bytes(), scoped.Body.Bytes()) {
		t.Fatal("warehouse export differs from the original output")
	}
	var result fileformat.Result
	if err := json.Unmarshal(before.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.FreeStock["ONT"] != 2 || result.FreeStock["CORD"] != 2 || result.FreeStock["ADAPTER"] != 1 ||
		result.Requests[2].ID != "R102" || result.Requests[2].Status != reservation.Waiting ||
		result.Requests[2].Shortages["CORD"] != 2 || result.Requests[2].Shortages["ONT"] != 2 {
		t.Fatalf("unexpected original result: %+v", result)
	}

	bad := call(handler, "POST", "/import", []byte(`{"stock":null,"requests":[]}`))
	expectCode(t, bad, 422)
	if !strings.Contains(bad.Body.String(), "поля stock и requests обязательны") {
		t.Fatalf("missing import error details: %s", bad.Body.String())
	}
	if unchanged := call(handler, "GET", "/export", nil); !bytes.Equal(before.Body.Bytes(), unchanged.Body.Bytes()) {
		t.Fatal("invalid import changed active state")
	}

	codes := make(chan int, 2)
	for range 2 {
		go func() {
			body, _ := json.Marshal(map[string]string{"expectedVersion": state.Version})
			codes <- call(handler, "POST", "/requests/R101/cancel-reservation", body).Code
		}()
	}
	first, second := <-codes, <-codes
	if min(first, second) != http.StatusOK || max(first, second) != http.StatusConflict {
		t.Fatalf("expected one cancellation and one conflict, received %d and %d", first, second)
	}
	after := call(handler, "GET", "/export", nil)
	expectCode(t, after, 200)
	if !strings.HasPrefix(after.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("export is not downloadable: %s", after.Header())
	}
	result = fileformat.Result{}
	if err := json.Unmarshal(after.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, request := range result.Requests {
		want := reservation.Reserved
		if request.ID == "R101" {
			want = reservation.Cancelled
		}
		if request.Status != want || len(request.Shortages) != 0 {
			t.Fatalf("unexpected request: %+v", request)
		}
	}
	if result.FreeStock["ONT"] != 1 || result.FreeStock["CORD"] != 0 || result.FreeStock["ADAPTER"] != 0 {
		t.Fatalf("unexpected free stock: %+v", result.FreeStock)
	}
}

func call(handler http.Handler, method, path string, body []byte) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, "/api/inventory"+path, bytes.NewReader(body))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	handler.ServeHTTP(response, request)
	return response
}

func expectCode(t *testing.T, response *httptest.ResponseRecorder, code int) {
	t.Helper()
	if response.Code != code {
		t.Fatalf("expected %d, received %d: %s", code, response.Code, response.Body)
	}
}
