package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func TestCatalogRoutesAndAppendImport(t *testing.T) {
	handler, _ := newTestHandler(t)
	post := func(path string, value any) stateViewDTO {
		t.Helper()
		response := doJSON(t, handler, http.MethodPost, "/api/inventory/"+path, value)
		expectCode(t, response, http.StatusCreated)
		return decode[stateViewDTO](t, response)
	}
	first := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses", map[string]string{"name": "Основной", "expectedVersion": "0"})
	expectCode(t, first, http.StatusCreated)
	warehouse := decode[warehouseResponse](t, first)
	if !strings.HasPrefix(warehouse.Warehouse.ID, "WH-") {
		t.Fatalf("ожидался автоматический код склада: %+v", warehouse)
	}
	view := post("materials", map[string]string{"name": "Кабель", "expectedVersion": warehouse.Version})
	sku := view.Materials[0].SKU
	duplicate := doJSON(t, handler, http.MethodPost, "/api/inventory/materials", map[string]string{"name": " кАБЕЛЬ ", "expectedVersion": view.Version})
	expectCode(t, duplicate, http.StatusConflict)
	if errorCode(t, duplicate) != inventory.CodeMaterialExists {
		t.Fatalf("ошибка уникальности: %s", duplicate.Body.String())
	}
	stock := doJSON(t, handler, http.MethodPut, "/api/inventory/warehouses/"+warehouse.Warehouse.ID+"/stock/"+sku, map[string]any{"onHand": 3, "expectedVersion": view.Version})
	expectCode(t, stock, http.StatusOK)
	view = decode[stateViewDTO](t, stock)
	view = post("requests", map[string]any{
		"id": "R1", "warehouseId": warehouse.Warehouse.ID, "priority": 1, "expectedVersion": view.Version,
		"items": []itemDTO{{SKU: sku, Quantity: 2}}, "newItems": []newItemDTO{{Name: "Разъём", Quantity: 1}},
	})
	if len(view.Materials) != 2 || len(view.Requests[0].Items) != 2 || view.Requests[0].Status != "waiting" || view.Requests[0].CreatedAt.IsZero() {
		t.Fatalf("создание заявки с материалом: %+v", view)
	}
	rename := doJSON(t, handler, http.MethodPut, "/api/inventory/materials/"+sku, map[string]string{"name": "Патч-корд", "expectedVersion": view.Version})
	expectCode(t, rename, http.StatusOK)
	view = decode[stateViewDTO](t, rename)
	remove := doJSON(t, handler, http.MethodDelete, "/api/inventory/materials/"+sku+"?expectedVersion="+view.Version, nil)
	expectCode(t, remove, http.StatusConflict)
	if errorCode(t, remove) != inventory.CodeMaterialInUse {
		t.Fatalf("удаление используемого материала: %s", remove.Body.String())
	}
	add := fmt.Sprintf(`{"warehouses":[{"id":"alias","name":"ОСНОВНОЙ"},{"id":"B","name":"Запасной"}],"stock":[{"warehouseId":"alias","sku":%q,"onHand":999},{"warehouseId":"B","sku":"патч-корд","onHand":5}],"requests":[{"id":"R1","warehouseId":"alias","createdAt":"2025-03-01T10:00:00+03:00","priority":3,"items":{%q:99}},{"id":"R2","warehouseId":"B","createdAt":"2025-03-01T10:00:00+03:00","priority":2,"items":{"ПАТЧ-КОРД":1}}]}`, sku, sku)
	imported := call(handler, http.MethodPost, "/multi/import", []byte(add))
	expectCode(t, imported, http.StatusOK)
	merged := decode[stateViewDTO](t, imported)
	if len(merged.Warehouses) != 2 || len(merged.Materials) != 2 || len(merged.Requests) != 2 || merged.Requests[0].Priority != 1 ||
		merged.Requests[1].Items[0].SKU != sku || merged.Requests[1].Status != "reserved" ||
		merged.Stock[0].OnHand != 5 || merged.Stock[1].OnHand != 3 {
		t.Fatalf("неверное объединение: %+v", merged)
	}
	if !merged.Requests[0].CreatedAt.Equal(view.Requests[0].CreatedAt) ||
		merged.Requests[1].CreatedAt != time.Date(2025, time.March, 1, 7, 0, 0, 0, time.UTC) {
		t.Fatalf("даты заявок из импорта: %+v", merged.Requests)
	}
	if report := merged.ImportReport; report == nil || !report.Changed || report.AddedRequests != 1 ||
		report.AddedWarehouses != 1 || report.SkippedStockRows != 1 || !slices.Equal(report.SkippedRequestIDs, []string{"R1"}) {
		t.Fatalf("неверный отчёт о частичном импорте: %+v", report)
	}
	exported := doJSON(t, handler, http.MethodGet, "/api/inventory/requests/export", nil)
	expectCode(t, exported, http.StatusOK)
	reimported := call(handler, http.MethodPost, "/multi/import", exported.Body.Bytes())
	expectCode(t, reimported, http.StatusOK)
	got := decode[stateViewDTO](t, reimported)
	if got.Version != merged.Version || got.ImportReport == nil || got.ImportReport.Changed ||
		!slices.Equal(got.ImportReport.SkippedRequestIDs, []string{"R1", "R2"}) {
		t.Fatalf("повторный импорт изменил состояние: %+v", got)
	}
	path := "/api/inventory/routes/B/" + warehouse.Warehouse.ID
	createdRoute := doJSON(t, handler, http.MethodPut, path, map[string]any{
		"costPerUnitKopecks": 150, "durationMinutes": 20, "expectedVersion": merged.Version,
	})
	expectCode(t, createdRoute, http.StatusOK)
	route := decode[routeResponse](t, createdRoute)
	editedRoute := doJSON(t, handler, http.MethodPut, path, map[string]any{
		"fromWarehouseId": warehouse.Warehouse.ID, "toWarehouseId": "B",
		"costPerUnitKopecks": 250, "durationMinutes": 30, "expectedVersion": route.Version,
	})
	expectCode(t, editedRoute, http.StatusOK)
	updated := decode[routeResponse](t, editedRoute)
	if updated.Route.CostPerUnitKopecks != 250 || updated.Route.DurationMinutes != 30 || updated.Route.FromWarehouseID != warehouse.Warehouse.ID {
		t.Fatalf("маршрут не обновлён: %+v", updated)
	}
	expectCode(t, doJSON(t, handler, http.MethodDelete, path+"?expectedVersion="+route.Version, nil), http.StatusConflict)
	expectCode(t, doJSON(t, handler, http.MethodDelete, path+"?expectedVersion="+updated.Version, nil), http.StatusNotFound)
	path = "/api/inventory/routes/" + warehouse.Warehouse.ID + "/B"
	expectCode(t, doJSON(t, handler, http.MethodDelete, path+"?expectedVersion="+updated.Version, nil), http.StatusOK)
	list := doJSON(t, handler, http.MethodGet, "/api/inventory/routes", nil)
	expectCode(t, list, http.StatusOK)
	if len(decode[routesResponse](t, list).Routes) != 0 {
		t.Fatal("маршрут остался в списке")
	}
}

func TestWarehouseStockAddsMaterialAtomically(t *testing.T) {
	handler, _ := newTestHandler(t)
	warehouse := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses",
		map[string]string{"name": "Основной", "expectedVersion": "0"})
	expectCode(t, warehouse, http.StatusCreated)
	start := decode[warehouseResponse](t, warehouse)
	path := "/api/inventory/warehouses/" + start.Warehouse.ID + "/stock"

	invalid := doJSON(t, handler, http.MethodPost, path,
		map[string]any{"name": "Клемма", "onHand": 0, "expectedVersion": start.Version})
	expectCode(t, invalid, http.StatusUnprocessableEntity)
	unchanged := decode[stateViewDTO](t, call(handler, http.MethodGet, "/state", nil))
	if len(unchanged.Materials) != 0 || len(unchanged.Stock) != 0 || unchanged.Version != start.Version {
		t.Fatalf("ошибка оставила материал или остаток: %+v", unchanged)
	}
	saved := doJSON(t, handler, http.MethodPost, path,
		map[string]any{"name": "Клемма", "onHand": 6, "expectedVersion": start.Version})
	expectCode(t, saved, http.StatusCreated)
	view := decode[stateViewDTO](t, saved)
	if len(view.Materials) != 1 || len(view.Stock) != 1 || view.Stock[0].SKU != view.Materials[0].SKU || view.Stock[0].OnHand != 6 {
		t.Fatalf("нет связи остатка и реестра: %+v", view)
	}
	duplicate := doJSON(t, handler, http.MethodPost, path,
		map[string]any{"name": " кЛЕММА ", "onHand": 7, "expectedVersion": view.Version})
	expectCode(t, duplicate, http.StatusConflict)
	if errorCode(t, duplicate) != inventory.CodeStockExists {
		t.Fatalf("неверная ошибка дубликата остатка: %s", duplicate.Body.String())
	}
	final := decode[stateViewDTO](t, call(handler, http.MethodGet, "/state", nil))
	if len(final.Materials) != 1 || len(final.Stock) != 1 || final.Stock[0].OnHand != 6 {
		t.Fatalf("повтор добавления изменил остаток: %+v", final)
	}
}

func TestCreateRequestWithMaterialAndInitialStock(t *testing.T) {
	handler, _ := newTestHandler(t)
	warehouse := doJSON(t, handler, http.MethodPost, "/api/inventory/warehouses",
		map[string]string{"name": "Основной", "expectedVersion": "0"})
	expectCode(t, warehouse, http.StatusCreated)
	start := decode[warehouseResponse](t, warehouse)
	request := map[string]any{
		"id": "R32", "warehouseId": start.Warehouse.ID, "priority": 1, "expectedVersion": start.Version,
		"newItems": []map[string]any{{"name": "OND", "quantity": 2, "initialStock": 0}},
	}
	expectCode(t, doJSON(t, handler, http.MethodPost, "/api/inventory/requests", request), http.StatusUnprocessableEntity)
	unchanged := decode[stateViewDTO](t, call(handler, http.MethodGet, "/state", nil))
	if len(unchanged.Materials) != 0 || len(unchanged.Stock) != 0 || len(unchanged.Requests) != 0 || unchanged.Version != start.Version {
		t.Fatalf("invalid stock left partial inventory: %+v", unchanged)
	}
	request["newItems"] = []map[string]any{{"name": "OND", "quantity": 2, "initialStock": 5}}
	created := doJSON(t, handler, http.MethodPost, "/api/inventory/requests", request)
	expectCode(t, created, http.StatusCreated)
	state := decode[stateViewDTO](t, created)
	if len(state.Materials) != 1 || len(state.Stock) != 1 || len(state.Requests) != 1 {
		t.Fatalf("expected material, stock and request: %+v", state)
	}
	stock, entry := state.Stock[0], state.Requests[0]
	if stock.SKU != state.Materials[0].SKU || stock.WarehouseID != start.Warehouse.ID || stock.OnHand != 5 ||
		stock.Reserved != 2 || stock.Free != 3 || entry.Status != "reserved" || entry.Items[0].SKU != stock.SKU {
		t.Fatalf("unexpected reservation or stock: %+v", state)
	}
}
