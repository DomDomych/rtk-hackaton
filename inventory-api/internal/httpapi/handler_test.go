package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"rtk-hackaton/inventory-api/internal/fileformat"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/inventory-api/internal/postgres"
	"rtk-hackaton/reservation"
)

func TestDemoScenario(t *testing.T) {
	store := &memoryStore{}
	checkDemo(t, NewHandler(inventory.New(store), func(context.Context) error { return nil }))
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
		checkDemo(t, NewHandler(inventory.New(store), store.Ping))
	}()

	reopened, err := postgres.Open(ctx, isolated.String())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	state, err := reopened.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Dataset.Free["ONT"] != 1 || state.Version != "2" {
		t.Fatalf("state did not persist: %+v", state)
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
	var state stateView
	if err := json.Unmarshal(imported.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}

	before := call(handler, "GET", "/export", nil)
	expectCode(t, before, 200)
	var result fileformat.Result
	if err := json.Unmarshal(before.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.FreeStock["ONT"] != 2 || result.FreeStock["CORD"] != 2 || result.FreeStock["ADAPTER"] != 1 ||
		result.Requests[2].ID != "R102" || result.Requests[2].Status != reservation.Waiting ||
		result.Requests[2].Shortages["CORD"] != 2 || result.Requests[2].Shortages["ONT"] != 2 {
		t.Fatalf("unexpected original result: %+v", result)
	}

	expectCode(t, call(handler, "POST", "/import", []byte(`{"stock":null,"requests":[]}`)), 422)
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
	handler.ServeHTTP(response, httptest.NewRequest(method, "/api/inventory"+path, bytes.NewReader(body)))
	return response
}

func expectCode(t *testing.T, response *httptest.ResponseRecorder, code int) {
	t.Helper()
	if response.Code != code {
		t.Fatalf("expected %d, received %d: %s", code, response.Code, response.Body)
	}
}

type memoryStore struct {
	lock    sync.Mutex
	state   inventory.State
	version int
}

func (m *memoryStore) Read(context.Context) (inventory.State, error) {
	m.lock.Lock()
	defer m.lock.Unlock()
	return m.state, nil
}

func (m *memoryStore) Update(_ context.Context, change func(inventory.State) (inventory.State, error)) (inventory.State, error) {
	m.lock.Lock()
	defer m.lock.Unlock()
	current := m.state
	if current.Dataset != nil {
		raw, _ := json.Marshal(current.Dataset)
		current.Dataset = new(reservation.Dataset)
		_ = json.Unmarshal(raw, current.Dataset)
	}
	next, err := change(current)
	if err != nil {
		return inventory.State{}, err
	}
	m.version++
	next.Version = fmt.Sprint(m.version)
	m.state = next
	return next, nil
}
