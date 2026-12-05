package platform

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rtk-hackaton/forecast-api/internal/forecast"
)

type readInventory struct {
	snapshot forecast.Snapshot
	calls    int
	failure  bool
}

func (i *readInventory) Read(_ context.Context, id string) (forecast.Snapshot, error) {
	i.calls++
	if id != "forecast-test-id" || i.failure {
		return forecast.Snapshot{}, errors.New("test inventory not available")
	}
	return i.snapshot, nil
}

func TestHistoryAndPinnedPlan(t *testing.T) {
	inventory := &readInventory{snapshot: forecast.Snapshot{
		DatasetID: "test", Version: "3",
		Warehouses: []forecast.Warehouse{{ID: "A"}},
		Materials:  []forecast.Material{{SKU: "ONT"}},
		Stock:      []forecast.Stock{{WarehouseID: "A", SKU: "ONT", Free: 4}},
	}}
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "history.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	handler := (API{Inventory: inventory, History: store, Now: func() time.Time { return now }}).Handler()
	const item = `{"warehouseId":"A","sku":"ONT","month":"2026-01","demand":12}`
	historyRequest := func(rows string) string { return `{"source":"actual","records":[` + rows + `]}` }
	imported := call(t, handler, "POST", "/history/import", historyRequest(item), 200)
	meta := decode[historyView](t, imported)
	reopened, err := OpenStore(path)
	if err != nil || reopened.Get().Revision != meta.Revision {
		t.Fatalf("history did not persist: %v", err)
	}
	for _, invalid := range []string{
		item + "," + item, strings.Replace(item, `"demand":12`, `"demand":-1`, 1),
		strings.Replace(item, `"demand":12`, `"demand":null`, 1),
		strings.Replace(item, "2026-01", "2027-01", 1),
		strings.Replace(item, `"ONT"`, `"UNKNOWN"`, 1),
	} {
		call(t, handler, "POST", "/history/import", historyRequest(invalid), 422)
		if store.Get().Revision != meta.Revision {
			t.Fatal("invalid import changed history")
		}
	}
	view := decode[historyView](t, call(t, handler, "GET", "/history?warehouseId=A&sku=ONT", "", 200))
	if len(view.Records) != 1 || view.Records[0].Demand != 12 {
		t.Fatalf("unexpected persisted history %+v", view)
	}
	options := url.Values{"warehouseId": {"A"}, "from": {"2027-01"}, "safetyPercent": {"0"}}
	before := inventory.calls
	plan := decode[forecast.Plan](t, call(t, handler, "GET", "/purchase-plan?"+options.Encode(), "", 200))
	if inventory.calls != before+1 || len(plan.Rows) != 1 || *plan.Rows[0].RecommendedPurchase != 8 {
		t.Fatalf("bad plan %v or usage of the inventory snapshot", plan)
	}
	options.Set("expectedDatasetId", plan.DatasetID)
	options.Set("expectedVersion", plan.Version)
	options.Set("expectedHistoryRevision", plan.HistoryRevision)
	options.Set("expectedAsOf", plan.AsOf)
	exportURL := "/purchase-plan/export?" + options.Encode()
	export := call(t, handler, "GET", exportURL, "", 200)
	if !strings.HasPrefix(export.Header().Get("Content-Disposition"), "attachment;") ||
		!reflect.DeepEqual(plan, decode[forecast.Plan](t, export)) {
		t.Fatal("wrong download format or a different plan was exported")
	}
	inventory.snapshot.DatasetID = "reloaded"
	call(t, handler, "GET", exportURL, "", 409)
	inventory.snapshot.DatasetID = plan.DatasetID
	inventory.snapshot.Version = "4"
	call(t, handler, "GET", exportURL, "", 409)
	inventory.snapshot.Version = plan.Version
	now = now.AddDate(0, 0, 1)
	call(t, handler, "GET", exportURL, "", 409)
	now = now.AddDate(0, 0, -1)
	call(t, handler, "POST", "/history/import", historyRequest(strings.Replace(item, "12", "13", 1)), 200)
	call(t, handler, "GET", exportURL, "", 409)
	inventory.failure = true
	call(t, handler, "GET", "/purchase-plan?"+options.Encode(), "", 503)
}

func call(t *testing.T, handler http.Handler, method, path, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, prefix+path, strings.NewReader(body))
	request.Header.Set("X-Request-ID", "forecast-test-id")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != status || response.Header().Get("X-Request-ID") != "forecast-test-id" {
		t.Fatalf("%s %s got %d: %s", method, path, response.Code, response.Body)
	}
	return response
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}
