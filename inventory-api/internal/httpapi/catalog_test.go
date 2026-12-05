package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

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
	if len(view.Materials) != 2 || len(view.Requests[0].Items) != 2 || view.Requests[0].Status != "waiting" {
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
	add := fmt.Sprintf(`{"warehouses":[{"id":"alias","name":"ОСНОВНОЙ"},{"id":"B","name":"Запасной"}],"stock":[{"warehouseId":"alias","sku":%q,"onHand":999},{"warehouseId":"B","sku":"патч-корд","onHand":5}],"requests":[{"id":"R1","warehouseId":"alias","priority":99,"items":{%q:99}},{"id":"R2","warehouseId":"B","priority":2,"items":{"ПАТЧ-КОРД":1}}]}`, sku, sku)
	imported := call(handler, http.MethodPost, "/multi/import", []byte(add))
	expectCode(t, imported, http.StatusOK)
	merged := decode[stateViewDTO](t, imported)
	if len(merged.Warehouses) != 2 || len(merged.Materials) != 2 || len(merged.Requests) != 2 || merged.Requests[0].Priority != 1 ||
		merged.Requests[1].Items[0].SKU != sku || merged.Requests[1].Status != "reserved" ||
		merged.Stock[0].OnHand != 5 || merged.Stock[1].OnHand != 3 {
		t.Fatalf("неверное объединение: %+v", merged)
	}
	exported := doJSON(t, handler, http.MethodGet, "/api/inventory/requests/export", nil)
	expectCode(t, exported, http.StatusOK)
	reimported := call(handler, http.MethodPost, "/multi/import", exported.Body.Bytes())
	expectCode(t, reimported, http.StatusOK)
	if got := decode[stateViewDTO](t, reimported); got.Version != merged.Version {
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
