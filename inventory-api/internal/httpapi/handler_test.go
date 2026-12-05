package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func newTestHandler(t *testing.T) (http.Handler, *inventory.Service) {
	t.Helper()
	service := inventory.NewService(inventory.NewStore())
	return NewHandler(service), service
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(payload)
	}
	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", "test-request")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decode[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %s: %v", recorder.Body.String(), err)
	}
	return value
}

func errorCode(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	body := decode[errorResponse](t, recorder)
	return body.Error.Code
}

func multiImportPayload() map[string]any {
	return map[string]any{
		"warehouses": []map[string]any{
			{"id": "W1", "name": "Склад назначения"},
			{"id": "W2", "name": "Донор"},
		},
		"stock": []map[string]any{
			{"warehouseId": "W1", "sku": "A", "onHand": 2},
			{"warehouseId": "W2", "sku": "A", "onHand": 3},
		},
		"requests": []map[string]any{
			{"id": "R1", "warehouseId": "W1", "priority": 1, "items": []map[string]any{{"sku": "A", "quantity": 5}}},
		},
		"routes": []map[string]any{
			{"fromWarehouseId": "W2", "toWarehouseId": "W1", "costPerUnitKopecks": 100, "durationMinutes": 60},
		},
	}
}

func TestHealthAndInvalidImport(t *testing.T) {
	handler, _ := newTestHandler(t)

	health := doJSON(t, handler, http.MethodGet, "/api/inventory/healthz", nil)
	if health.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d", health.Code)
	}
	missing := doJSON(t, handler, http.MethodPost, "/api/inventory/import", map[string]any{})
	if missing.Code != http.StatusUnprocessableEntity {
		t.Fatalf("ожидался 422, получен %d", missing.Code)
	}
}

func TestWarehousesOverHTTP(t *testing.T) {
	handler, _ := newTestHandler(t)

	created := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{
		"id": "W1", "name": "Главный склад", "expectedVersion": "0",
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("ожидался 201, получен %d: %s", created.Code, created.Body.String())
	}
	body := decode[warehouseResponse](t, created)
	if body.Warehouse.ID != "W1" || body.Version != "1" {
		t.Fatalf("неожиданный ответ: %+v", body)
	}
	if created.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("неожиданный Content-Type: %s", created.Header().Get("Content-Type"))
	}

	list := doJSON(t, handler, http.MethodGet, "/api/inventory/warehouses", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d", list.Code)
	}
	warehouses := decode[warehousesResponse](t, list)
	if len(warehouses.Warehouses) != 1 || warehouses.Warehouses[0].Name != "Главный склад" {
		t.Fatalf("неожиданный список складов: %+v", warehouses)
	}

	duplicate := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{
		"id": "W1", "name": "Дубль", "expectedVersion": "1",
	})
	if duplicate.Code != http.StatusConflict || errorCode(t, duplicate) != inventory.CodeWarehouseExists {
		t.Fatalf("ожидался конфликт склада, получен %d: %s", duplicate.Code, duplicate.Body.String())
	}

	stale := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{
		"id": "W2", "name": "Второй", "expectedVersion": "0",
	})
	if stale.Code != http.StatusConflict || errorCode(t, stale) != inventory.CodeStaleVersion {
		t.Fatalf("ожидался конфликт версии, получен %d: %s", stale.Code, stale.Body.String())
	}

	invalid := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{
		"id": "W 2", "name": "Второй", "expectedVersion": "1",
	})
	if invalid.Code != http.StatusUnprocessableEntity || errorCode(t, invalid) != inventory.CodeValidationFailed {
		t.Fatalf("ожидалась ошибка проверки, получен %d: %s", invalid.Code, invalid.Body.String())
	}
}

func TestRoutesOverHTTP(t *testing.T) {
	handler, _ := newTestHandler(t)
	version := "0"
	for _, id := range []string{"W1", "W2"} {
		created := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{
			"id": id, "name": "Склад " + id, "expectedVersion": version,
		})
		if created.Code != http.StatusCreated {
			t.Fatalf("создание склада %s: %d %s", id, created.Code, created.Body.String())
		}
		version = decode[warehouseResponse](t, created).Version
	}

	route := doJSON(t, handler, http.MethodPut, "/api/inventory/routes/W1/W2", map[string]any{
		"costPerUnitKopecks": 0, "durationMinutes": 15, "expectedVersion": version,
	})
	if route.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d: %s", route.Code, route.Body.String())
	}
	body := decode[routeResponse](t, route)
	if body.Route.FromWarehouseID != "W1" || body.Route.CostPerUnitKopecks != 0 || body.Version != "3" {
		t.Fatalf("неожиданный маршрут: %+v", body)
	}

	list := doJSON(t, handler, http.MethodGet, "/api/inventory/routes", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d", list.Code)
	}
	if len(decode[routesResponse](t, list).Routes) != 1 {
		t.Fatalf("неожиданный список маршрутов: %s", list.Body.String())
	}

	missingDuration := doJSON(t, handler, http.MethodPut, "/api/inventory/routes/W2/W1", map[string]any{
		"costPerUnitKopecks": 10, "expectedVersion": "3",
	})
	if missingDuration.Code != http.StatusUnprocessableEntity {
		t.Fatalf("ожидался 422, получен %d: %s", missingDuration.Code, missingDuration.Body.String())
	}
}

func TestMultiImportAndStateOverHTTP(t *testing.T) {
	handler, _ := newTestHandler(t)

	imported := doJSON(t, handler, http.MethodPost, "/api/inventory/multi/import", multiImportPayload())
	if imported.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d: %s", imported.Code, imported.Body.String())
	}
	view := decode[stateViewDTO](t, imported)
	if view.Version != "1" || view.Mode != inventory.ModeMulti || view.DatasetID == "" {
		t.Fatalf("неожиданное состояние: %+v", view)
	}
	if len(view.Warehouses) != 2 || len(view.Requests) != 1 || len(view.Stock) != 2 {
		t.Fatalf("неполное состояние: %+v", view)
	}
	if view.Requests[0].Status != string(inventory.StatusWaiting) {
		t.Fatalf("неожиданный статус заявки: %+v", view.Requests[0])
	}
	if len(view.Requests[0].Shortages) != 1 || view.Requests[0].Shortages[0] != (itemDTO{SKU: "A", Quantity: 3}) {
		t.Fatalf("ожидался дефицит 3 A: %s", imported.Body.String())
	}
	if !strings.Contains(imported.Body.String(), `"datasetId"`) || !strings.Contains(imported.Body.String(), `"warehouseId"`) {
		t.Fatalf("поля не в camelCase: %s", imported.Body.String())
	}

	state := doJSON(t, handler, http.MethodGet, "/api/inventory/state", nil)
	if state.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d", state.Code)
	}
	if decode[stateViewDTO](t, state).DatasetID != view.DatasetID {
		t.Fatal("state вернул другой набор")
	}

	unknown := doJSON(t, handler, http.MethodPost, "/api/inventory/multi/import", map[string]any{"unknown": true})
	if unknown.Code != http.StatusBadRequest || errorCode(t, unknown) != inventory.CodeInvalidRequest {
		t.Fatalf("ожидался 400, получен %d: %s", unknown.Code, unknown.Body.String())
	}

	invalid := multiImportPayload()
	invalid["routes"] = []map[string]any{
		{"fromWarehouseId": "W2", "toWarehouseId": "W9", "costPerUnitKopecks": 1, "durationMinutes": 1},
	}
	rejected := doJSON(t, handler, http.MethodPost, "/api/inventory/multi/import", invalid)
	if rejected.Code != http.StatusUnprocessableEntity || errorCode(t, rejected) != inventory.CodeValidationFailed {
		t.Fatalf("ожидался 422, получен %d: %s", rejected.Code, rejected.Body.String())
	}
}

func TestStockReceiptOverHTTP(t *testing.T) {
	handler, _ := newTestHandler(t)
	imported := doJSON(t, handler, http.MethodPost, "/api/inventory/multi/import", multiImportPayload())
	if imported.Code != http.StatusOK {
		t.Fatalf("импорт: %d %s", imported.Code, imported.Body.String())
	}

	receipt := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses/W1/stock-receipts", map[string]any{
		"items":           []map[string]any{{"sku": "A", "quantity": 5}},
		"expectedVersion": "1",
	})
	if receipt.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d: %s", receipt.Code, receipt.Body.String())
	}
	view := decode[stateViewDTO](t, receipt)
	if view.Version != "2" {
		t.Fatalf("ожидалась версия 2, получена %s", view.Version)
	}
	found := false
	for _, item := range view.Stock {
		if item.WarehouseID == "W1" && item.SKU == "A" {
			found = true
			if item.OnHand != 7 || item.Reserved != 5 || item.Free != 2 {
				t.Fatalf("неожиданный остаток: %+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("остаток W1/A не найден: %+v", view.Stock)
	}

	unknownWarehouse := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses/W9/stock-receipts", map[string]any{
		"items": []map[string]any{{"sku": "A", "quantity": 1}}, "expectedVersion": "2",
	})
	if unknownWarehouse.Code != http.StatusNotFound {
		t.Fatalf("ожидался 404, получен %d: %s", unknownWarehouse.Code, unknownWarehouse.Body.String())
	}
}

func TestShipmentsAndReceiveOverHTTP(t *testing.T) {
	handler, service := newTestHandler(t)
	imported := doJSON(t, handler, http.MethodPost, "/api/inventory/multi/import", multiImportPayload())
	if imported.Code != http.StatusOK {
		t.Fatalf("импорт: %d %s", imported.Code, imported.Body.String())
	}
	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	now := time.Now().UTC()
	dispatched, err := service.Dispatch(inventory.DispatchPlan{
		PlanID:    "PLAN-1",
		DatasetID: state.DatasetID,
		Version:   state.Version,
		RequestID: "R1",
		ExpiresAt: now.Add(10 * time.Minute),
		LocalHolds: []inventory.ItemQuantity{
			{SKU: "A", Quantity: 2},
		},
		Transfers: []inventory.Transfer{{
			FromWarehouseID: "W2",
			ToWarehouseID:   "W1",
			Items:           []inventory.ItemQuantity{{SKU: "A", Quantity: 3}},
			CostKopecks:     300,
			DurationMinutes: 60,
		}},
	})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(dispatched.Shipments) != 1 {
		t.Fatalf("ожидалась одна перевозка, получено %d", len(dispatched.Shipments))
	}

	list := doJSON(t, handler, http.MethodGet, "/api/inventory/shipments?status=in_transit&warehouseId=W2", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d: %s", list.Code, list.Body.String())
	}
	shipments := decode[shipmentsResponse](t, list)
	if len(shipments.Shipments) != 1 || shipments.Shipments[0].PlanID != "PLAN-1" {
		t.Fatalf("неожиданная выборка: %+v", shipments)
	}
	shipment := shipments.Shipments[0]
	if shipment.ExpectedArrivalAt == "" || !strings.HasSuffix(shipment.ExpectedArrivalAt, "Z") {
		t.Fatalf("время прибытия не в UTC: %s", shipment.ExpectedArrivalAt)
	}
	if len(shipment.PathWarehouseIDs) != 2 {
		t.Fatalf("неожиданный путь: %+v", shipment.PathWarehouseIDs)
	}

	received := doJSON(t, handler, http.MethodPost, "/api/inventory/shipments/"+shipment.ID+"/receive", nil)
	if received.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d: %s", received.Code, received.Body.String())
	}
	body := decode[shipmentResponse](t, received)
	if body.Shipment.Status != string(inventory.ShipmentReceived) {
		t.Fatalf("неожиданный статус: %+v", body)
	}
	version := body.Version

	repeated := doJSON(t, handler, http.MethodPost, "/api/inventory/shipments/"+shipment.ID+"/receive", nil)
	if repeated.Code != http.StatusOK {
		t.Fatalf("повторная приёмка: %d %s", repeated.Code, repeated.Body.String())
	}
	if decode[shipmentResponse](t, repeated).Version != version {
		t.Fatalf("повторная приёмка изменила версию: %s", repeated.Body.String())
	}

	missing := doJSON(t, handler, http.MethodPost, "/api/inventory/shipments/missing/receive", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("ожидался 404, получен %d", missing.Code)
	}
	errorBody := decode[errorResponse](t, missing)
	if errorBody.Error.Code != inventory.CodeShipmentNotFound || errorBody.Error.RequestID != "test-request" {
		t.Fatalf("неожиданная ошибка: %+v", errorBody)
	}
}

func TestCancelRequestOverHTTP(t *testing.T) {
	handler, service := newTestHandler(t)
	imported := doJSON(t, handler, http.MethodPost, "/api/inventory/multi/import", multiImportPayload())
	if imported.Code != http.StatusOK {
		t.Fatalf("импорт: %d %s", imported.Code, imported.Body.String())
	}
	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}

	cancelled := doJSON(t, handler, http.MethodPost, "/api/inventory/requests/R1/cancel", map[string]any{
		"expectedVersion": state.Version,
	})
	if cancelled.Code != http.StatusOK {
		t.Fatalf("ожидался 200, получен %d: %s", cancelled.Code, cancelled.Body.String())
	}
	view := decode[stateViewDTO](t, cancelled)
	if view.Requests[0].Status != string(inventory.StatusCancelled) {
		t.Fatalf("неожиданный статус: %+v", view.Requests[0])
	}

	repeated := doJSON(t, handler, http.MethodPost, "/api/inventory/requests/R1/cancel", map[string]any{
		"expectedVersion": view.Version,
	})
	if repeated.Code != http.StatusOK {
		t.Fatalf("повторная отмена: %d %s", repeated.Code, repeated.Body.String())
	}

	stale := doJSON(t, handler, http.MethodPost, "/api/inventory/requests/R1/cancel", map[string]any{
		"expectedVersion": state.Version,
	})
	if stale.Code != http.StatusConflict || errorCode(t, stale) != inventory.CodeStaleVersion {
		t.Fatalf("ожидался конфликт версии, получен %d: %s", stale.Code, stale.Body.String())
	}
}

func TestEditableRequestLifecycleOverHTTP(t *testing.T) {
	handler, _ := newTestHandler(t)
	created := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{"id": "A", "name": "Главный", "expectedVersion": "0"})
	if created.Code != http.StatusCreated {
		t.Fatalf("создание склада: %d %s", created.Code, created.Body.String())
	}
	material := doJSON(t, handler, http.MethodPost, "/api/inventory/materials", map[string]any{"name": "ONT", "expectedVersion": "1"})
	if material.Code != http.StatusCreated {
		t.Fatalf("создание материала: %d %s", material.Code, material.Body.String())
	}
	catalog := decode[stateViewDTO](t, material)
	sku := catalog.Materials[0].SKU
	stock := doJSON(t, handler, http.MethodPut, "/api/inventory/warehouses/A/stock/"+sku, map[string]any{"onHand": 3, "expectedVersion": catalog.Version})
	if stock.Code != http.StatusOK {
		t.Fatalf("создание остатка: %d %s", stock.Code, stock.Body.String())
	}
	view := decode[stateViewDTO](t, stock)
	request := doJSON(t, handler, http.MethodPost, "/api/inventory/requests", map[string]any{
		"id": "R1", "warehouseId": "A", "priority": 1,
		"items": []map[string]any{{"sku": sku, "quantity": 2}}, "expectedVersion": view.Version,
	})
	if request.Code != http.StatusCreated {
		t.Fatalf("создание заявки: %d %s", request.Code, request.Body.String())
	}
	view = decode[stateViewDTO](t, request)
	if view.Requests[0].Status != string(inventory.StatusReserved) {
		t.Fatalf("ожидался резерв: %s", request.Body.String())
	}
	exported := doJSON(t, handler, http.MethodGet, "/api/inventory/requests/export", nil)
	if exported.Code != http.StatusOK || !strings.Contains(exported.Body.String(), "\n      \"id\": \"R1\"") {
		t.Fatalf("выгрузка заявок: %d %s", exported.Code, exported.Body.String())
	}
	cancelled := doJSON(t, handler, http.MethodPost, "/api/inventory/requests/R1/cancel", map[string]any{"expectedVersion": view.Version})
	if cancelled.Code != http.StatusOK {
		t.Fatalf("отмена резерва: %d %s", cancelled.Code, cancelled.Body.String())
	}
	view = decode[stateViewDTO](t, cancelled)
	if view.Requests[0].Status != string(inventory.StatusCancelled) || view.Stock[0].Free != 3 {
		t.Fatalf("резерв не снят: %s", cancelled.Body.String())
	}
	second := doJSON(t, handler, http.MethodPost, "/api/inventory/requests", map[string]any{
		"id": "R2", "warehouseId": "A", "priority": 1,
		"items": []map[string]any{{"sku": sku, "quantity": 2}}, "expectedVersion": view.Version,
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("вторая заявка: %d %s", second.Code, second.Body.String())
	}
	view = decode[stateViewDTO](t, second)
	completed := doJSON(t, handler, http.MethodPost, "/api/inventory/requests/R2/complete", map[string]any{"expectedVersion": view.Version})
	if completed.Code != http.StatusOK {
		t.Fatalf("выполнение: %d %s", completed.Code, completed.Body.String())
	}
	view = decode[stateViewDTO](t, completed)
	if view.Requests[1].Status != string(inventory.StatusCompleted) || view.Stock[0].OnHand != 1 {
		t.Fatalf("материал не списан: %s", completed.Body.String())
	}
	rejected := doJSON(t, handler, http.MethodPost, "/api/inventory/requests/R2/cancel", map[string]any{"expectedVersion": view.Version})
	if rejected.Code != http.StatusConflict || errorCode(t, rejected) != inventory.CodeRequestNotCancellable {
		t.Fatalf("выполненную заявку нельзя отменить: %d %s", rejected.Code, rejected.Body.String())
	}
}

func TestRequestLimits(t *testing.T) {
	handler, _ := newTestHandler(t)

	oversized := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]any{
		"id": "W1", "name": strings.Repeat("x", 2<<20), "expectedVersion": "0",
	})
	if oversized.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("ожидался 413, получен %d", oversized.Code)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/inventory/warehouses", strings.NewReader("{not json"))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("ожидался 400, получен %d", recorder.Code)
	}
}

func TestUnknownRouteReturnsNotFound(t *testing.T) {
	handler, _ := newTestHandler(t)
	recorder := doJSON(t, handler, http.MethodGet, "/api/inventory/unknown", nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("ожидался 404, получен %d", recorder.Code)
	}
	if errorCode(t, recorder) != inventory.CodeNotFound {
		t.Fatalf("ожидался JSON с кодом NOT_FOUND: %s", recorder.Body.String())
	}
	if recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("неожиданный Content-Type: %s", recorder.Header().Get("Content-Type"))
	}

	method := doJSON(t, handler, http.MethodDelete, "/api/inventory/warehouses", nil)
	if method.Code != http.StatusMethodNotAllowed {
		t.Fatalf("ожидался 405, получен %d", method.Code)
	}
	if errorCode(t, method) != inventory.CodeMethodNotAllowed {
		t.Fatalf("ожидался JSON с кодом METHOD_NOT_ALLOWED: %s", method.Body.String())
	}
}
