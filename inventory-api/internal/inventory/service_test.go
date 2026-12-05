package inventory

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMultiImportRejectsOversizedCollections(t *testing.T) {
	service := newTestService(t)
	initial, err := service.MultiImport(standardDataset())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct {
		name string
		data Dataset
	}{
		{"stock", Dataset{Stock: make([]StockItem, maxImportStock+1)}},
		{"requests", Dataset{Requests: make([]Request, maxItemsPerList+1)}},
		{"routes", Dataset{Routes: make([]Route, maxImportRoutes+1)}},
	} {
		t.Run(entry.name, func(t *testing.T) {
			_, err := service.MultiImport(entry.data)
			if CodeOf(err) != CodeValidationFailed || !strings.Contains(MessageOf(err), entry.name) {
				t.Fatalf("unexpected validation: %v", err)
			}
			after, err := service.StateView()
			if err != nil || after.DatasetID != initial.DatasetID || after.Version != initial.Version {
				t.Fatalf("rejected import changed inventory: version=%s, error=%v", after.Version, err)
			}
		})
	}
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	service := NewService(NewStore())
	service.now = func() time.Time {
		return time.Date(2026, 2, 3, 10, 0, 0, 0, time.UTC)
	}
	return service
}

func standardDataset() Dataset {
	return Dataset{
		Warehouses: []Warehouse{
			{ID: "W1", Name: "Склад назначения"},
			{ID: "W2", Name: "Донор А"},
			{ID: "W3", Name: "Донор Б"},
		},
		Stock: []StockItem{
			{WarehouseID: "W1", SKU: "A", OnHand: 2},
			{WarehouseID: "W2", SKU: "A", OnHand: 3},
			{WarehouseID: "W3", SKU: "B", OnHand: 4},
		},
		Requests: []Request{
			{ID: "R1", WarehouseID: "W1", Priority: 1, Items: []ItemQuantity{
				{SKU: "A", Quantity: 5},
				{SKU: "B", Quantity: 4},
			}},
		},
		Routes: []Route{
			{FromWarehouseID: "W2", ToWarehouseID: "W1", CostPerUnitKopecks: 100, DurationMinutes: 60},
			{FromWarehouseID: "W3", ToWarehouseID: "W1", CostPerUnitKopecks: 50, DurationMinutes: 120},
		},
	}
}

func mustImport(t *testing.T, service *Service, dataset Dataset) StateView {
	t.Helper()
	view, err := service.MultiImport(dataset)
	if err != nil {
		t.Fatalf("MultiImport: %v", err)
	}
	assertInvariants(t, service)
	return view
}

func standardPlan(view StateView, service *Service) DispatchPlan {
	return DispatchPlan{
		PlanID:    "PLAN-1",
		DatasetID: view.DatasetID,
		Version:   view.Version,
		RequestID: "R1",
		ExpiresAt: service.now().Add(10 * time.Minute),
		LocalHolds: []ItemQuantity{
			{SKU: "A", Quantity: 2},
		},
		Transfers: []Transfer{
			{
				FromWarehouseID: "W2",
				ToWarehouseID:   "W1",
				Items:           []ItemQuantity{{SKU: "A", Quantity: 3}},
				CostKopecks:     300,
				DurationMinutes: 60,
			},
			{
				FromWarehouseID: "W3",
				ToWarehouseID:   "W1",
				Items:           []ItemQuantity{{SKU: "B", Quantity: 4}},
				CostKopecks:     200,
				DurationMinutes: 120,
			},
		},
	}
}

func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("ожидалась ошибка %s, получен успех", code)
	}
	if CodeOf(err) != code {
		t.Fatalf("ожидался код %s, получен %s (%v)", code, CodeOf(err), err)
	}
}

func assertStock(t *testing.T, view StateView, warehouseID, sku string, onHand, reserved, held int64) {
	t.Helper()
	for _, item := range view.Stock {
		if item.WarehouseID == warehouseID && item.SKU == sku {
			if item.OnHand != onHand || item.Reserved != reserved || item.Held != held {
				t.Fatalf("%s/%s: ожидалось onHand=%d reserved=%d held=%d, получено onHand=%d reserved=%d held=%d",
					warehouseID, sku, onHand, reserved, held, item.OnHand, item.Reserved, item.Held)
			}
			return
		}
	}
	t.Fatalf("остаток %s/%s не найден", warehouseID, sku)
}

func assertInvariants(t *testing.T, service *Service) {
	t.Helper()
	var view StateView
	holds := make(map[stockKey]int64)
	if err := service.store.Read(func(tx *Tx) error {
		view = tx.StateView()
		for key, quantity := range tx.state.holds {
			request, ok := tx.Request(key.RequestID)
			if !ok {
				t.Fatalf("удержание ссылается на неизвестную заявку %s", key.RequestID)
			}
			holds[stockKey{WarehouseID: request.WarehouseID, SKU: key.SKU}] += quantity
		}
		return nil
	}); err != nil {
		t.Fatalf("чтение состояния: %v", err)
	}
	for _, item := range view.Stock {
		if item.OnHand < 0 || item.Reserved < 0 || item.Held < 0 {
			t.Fatalf("отрицательный остаток %s/%s: %+v", item.WarehouseID, item.SKU, item)
		}
		if item.Free() < 0 {
			t.Fatalf("отрицательный свободный остаток %s/%s: %+v", item.WarehouseID, item.SKU, item)
		}
		if item.Free() != item.OnHand-item.Reserved-item.Held {
			t.Fatalf("нарушен free = onHand - reserved - held для %s/%s", item.WarehouseID, item.SKU)
		}
		if item.Held != holds[stockKey{WarehouseID: item.WarehouseID, SKU: item.SKU}] {
			t.Fatalf("held %s/%s=%d не совпадает с суммой удержаний %d",
				item.WarehouseID, item.SKU, item.Held, holds[stockKey{WarehouseID: item.WarehouseID, SKU: item.SKU}])
		}
	}
}

func findShipment(t *testing.T, shipments []Shipment, from string) Shipment {
	t.Helper()
	for _, shipment := range shipments {
		if shipment.FromWarehouseID == from {
			return shipment
		}
	}
	t.Fatalf("перевозка из %s не найдена", from)
	return Shipment{}
}

func TestEmptyStateIsValid(t *testing.T) {
	service := newTestService(t)
	view, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	if view.Version != EmptyVersion || view.DatasetID != "" || view.Mode != ModeMulti {
		t.Fatalf("неожиданное пустое состояние: %+v", view)
	}
	if view.Warehouses == nil || view.Requests == nil || view.Stock == nil {
		t.Fatal("пустые коллекции должны быть пустыми массивами")
	}
	if _, _, err := service.ReceiveShipment("missing"); err == nil {
		t.Fatal("ожидалась ошибка приёмки в пустом состоянии")
	} else {
		assertCode(t, err, CodeShipmentNotFound)
	}
}

func TestMultiImportBuildsMultiWarehouseState(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	if view.Mode != ModeMulti {
		t.Fatalf("ожидался режим %s, получен %s", ModeMulti, view.Mode)
	}
	if view.Version != "1" {
		t.Fatalf("ожидалась версия 1, получена %s", view.Version)
	}
	if view.DatasetID == "" {
		t.Fatal("datasetId не заполнен")
	}
	if len(view.Warehouses) != 3 || view.Warehouses[0].ID != "W1" {
		t.Fatalf("склады не отсортированы: %+v", view.Warehouses)
	}
	if len(view.Requests) != 1 || view.Requests[0].Status != StatusWaiting {
		t.Fatalf("заявка не в статусе waiting: %+v", view.Requests)
	}
	assertStock(t, view, "W1", "A", 2, 0, 0)
}

func TestMultiImportKeepsPreviousDatasetOnError(t *testing.T) {
	service := newTestService(t)
	before := mustImport(t, service, standardDataset())

	broken := standardDataset()
	broken.Requests[0].WarehouseID = "UNKNOWN"
	if _, err := service.MultiImport(broken); err == nil {
		t.Fatal("ожидалась ошибка проверки набора")
	} else {
		assertCode(t, err, CodeValidationFailed)
	}

	after, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	if after.DatasetID != before.DatasetID || after.Version != before.Version {
		t.Fatalf("ошибочный импорт изменил набор: было %s/%s, стало %s/%s",
			before.DatasetID, before.Version, after.DatasetID, after.Version)
	}
	if len(after.Stock) != len(before.Stock) {
		t.Fatal("ошибочный импорт изменил остатки")
	}
}

func TestCreateWarehouseValidatesVersionAndIdentifier(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	warehouse, version, err := service.CreateWarehouse("W4", "Новый склад", view.Version)
	if err != nil {
		t.Fatalf("CreateWarehouse: %v", err)
	}
	if warehouse.ID != "W4" || version != "2" {
		t.Fatalf("неожиданный результат: %+v версия %s", warehouse, version)
	}
	if _, _, err := service.CreateWarehouse("W4", "Дубль", version); err == nil {
		t.Fatal("ожидалась ошибка повторного склада")
	} else {
		assertCode(t, err, CodeWarehouseExists)
	}
	if _, _, err := service.CreateWarehouse("W5", "Склад", view.Version); err == nil {
		t.Fatal("ожидалась ошибка устаревшей версии")
	} else {
		assertCode(t, err, CodeStaleVersion)
	}
	if _, _, err := service.CreateWarehouse("W 6", "Склад", version); err == nil {
		t.Fatal("ожидалась ошибка идентификатора")
	} else {
		assertCode(t, err, CodeValidationFailed)
	}
}

func TestPutRouteValidatesWarehousesAndValues(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	route, version, err := service.PutRoute(Route{
		FromWarehouseID:    "W1",
		ToWarehouseID:      "W2",
		CostPerUnitKopecks: 250,
		DurationMinutes:    45,
	}, view.Version)
	if err != nil {
		t.Fatalf("PutRoute: %v", err)
	}
	if route.CostPerUnitKopecks != 250 || version != "2" {
		t.Fatalf("неожиданный маршрут: %+v версия %s", route, version)
	}
	routes, err := service.Routes()
	if err != nil {
		t.Fatalf("Routes: %v", err)
	}
	if len(routes) != 3 {
		t.Fatalf("ожидалось 3 маршрута, получено %d", len(routes))
	}
	if _, _, err := service.PutRoute(Route{FromWarehouseID: "W1", ToWarehouseID: "W1", CostPerUnitKopecks: 1, DurationMinutes: 1}, version); err == nil {
		t.Fatal("ожидалась ошибка маршрута на тот же склад")
	} else {
		assertCode(t, err, CodeValidationFailed)
	}
	if _, _, err := service.PutRoute(Route{FromWarehouseID: "W1", ToWarehouseID: "W9", CostPerUnitKopecks: 1, DurationMinutes: 1}, version); err == nil {
		t.Fatal("ожидалась ошибка неизвестного склада")
	} else {
		assertCode(t, err, CodeWarehouseNotFound)
	}
	if _, _, err := service.PutRoute(Route{FromWarehouseID: "W1", ToWarehouseID: "W2", CostPerUnitKopecks: -1, DurationMinutes: 1}, version); err == nil {
		t.Fatal("ожидалась ошибка отрицательного тарифа")
	} else {
		assertCode(t, err, CodeValidationFailed)
	}
}

func TestReceiveStockIncreasesOnHand(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	updated, err := service.ReceiveStock("W1", []ItemQuantity{{SKU: "B", Quantity: 7}}, view.Version)
	if err != nil {
		t.Fatalf("ReceiveStock: %v", err)
	}
	assertStock(t, updated, "W1", "B", 7, 0, 0)
	if updated.Version != "2" {
		t.Fatalf("ожидалась версия 2, получена %s", updated.Version)
	}
	assertInvariants(t, service)

	if _, err := service.ReceiveStock("W9", []ItemQuantity{{SKU: "B", Quantity: 1}}, "2"); err == nil {
		t.Fatal("ожидалась ошибка неизвестного склада")
	} else {
		assertCode(t, err, CodeWarehouseNotFound)
	}
	if _, err := service.ReceiveStock("W1", []ItemQuantity{{SKU: "B", Quantity: 0}}, "2"); err == nil {
		t.Fatal("ожидалась ошибка нулевого количества")
	} else {
		assertCode(t, err, CodeValidationFailed)
	}
}

func TestDispatchCreatesShipmentsAndHoldsLocalPart(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	result, err := service.Dispatch(standardPlan(view, service))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(result.Shipments) != 2 {
		t.Fatalf("ожидалось 2 перевозки, получено %d", len(result.Shipments))
	}
	if result.Version != "2" {
		t.Fatalf("ожидалась версия 2, получена %s", result.Version)
	}
	first := findShipment(t, result.Shipments, "W2")
	if first.CostKopecks != 300 {
		t.Fatalf("неожиданная стоимость перевозки: %+v", first)
	}
	if !first.ExpectedArrivalAt.Equal(service.now().Add(60 * time.Minute)) {
		t.Fatalf("неожиданное время прибытия: %s", first.ExpectedArrivalAt)
	}
	if first.Status != ShipmentInTransit {
		t.Fatalf("неожиданный статус перевозки: %s", first.Status)
	}
	if len(first.PathWarehouseIDs) != 2 || first.PathWarehouseIDs[0] != "W2" || first.PathWarehouseIDs[1] != "W1" {
		t.Fatalf("неожиданный путь: %+v", first.PathWarehouseIDs)
	}

	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, state, "W1", "A", 2, 0, 2)
	assertStock(t, state, "W2", "A", 0, 0, 0)
	assertStock(t, state, "W3", "B", 0, 0, 0)
	if state.Requests[0].Status != StatusWaitingDelivery {
		t.Fatalf("ожидался статус waiting_delivery, получен %s", state.Requests[0].Status)
	}
	assertInvariants(t, service)
}

func TestDispatchIsIdempotentByPlanID(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	plan := standardPlan(view, service)

	first, err := service.Dispatch(plan)
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	second, err := service.Dispatch(plan)
	if err != nil {
		t.Fatalf("повторный Dispatch: %v", err)
	}
	if len(second.Shipments) != len(first.Shipments) {
		t.Fatalf("повтор вернул %d перевозок вместо %d", len(second.Shipments), len(first.Shipments))
	}
	for index := range first.Shipments {
		if first.Shipments[index].ID != second.Shipments[index].ID {
			t.Fatalf("повтор вернул другую перевозку: %s и %s", first.Shipments[index].ID, second.Shipments[index].ID)
		}
	}
	if second.Version != first.Version {
		t.Fatalf("повтор изменил версию: %s и %s", first.Version, second.Version)
	}
	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, state, "W2", "A", 0, 0, 0)
	assertStock(t, state, "W1", "A", 2, 0, 2)
	assertInvariants(t, service)
}

func TestDispatchRejectsStaleVersionAndExpiredPlan(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	stale := standardPlan(view, service)
	stale.Version = "0"
	if _, err := service.Dispatch(stale); err == nil {
		t.Fatal("ожидалась ошибка устаревшей версии плана")
	} else {
		assertCode(t, err, CodeStalePlan)
	}

	expired := standardPlan(view, service)
	expired.ExpiresAt = service.now()
	if _, err := service.Dispatch(expired); err == nil {
		t.Fatal("ожидалась ошибка истёкшего плана")
	} else {
		assertCode(t, err, CodePlanExpired)
	}

	foreign := standardPlan(view, service)
	foreign.DatasetID = "other"
	if _, err := service.Dispatch(foreign); err == nil {
		t.Fatal("ожидалась ошибка чужого набора")
	} else {
		assertCode(t, err, CodeStalePlan)
	}
}

func TestDispatchRejectsIncompleteKit(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	plan := standardPlan(view, service)
	plan.Transfers[1].Items = []ItemQuantity{{SKU: "B", Quantity: 3}}
	plan.Transfers[1].CostKopecks = 150
	if _, err := service.Dispatch(plan); err == nil {
		t.Fatal("ожидалась ошибка неполного комплекта")
	} else {
		assertCode(t, err, CodeInvalidPlan)
	}
	assertStock(t, view, "W2", "A", 3, 0, 0)
}

func TestDispatchRejectsStaleTariffAndMissingRoute(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	cheap := standardPlan(view, service)
	cheap.Transfers[0].CostKopecks = 1
	if _, err := service.Dispatch(cheap); err == nil {
		t.Fatal("ожидалась ошибка устаревшего тарифа")
	} else {
		assertCode(t, err, CodeStalePlan)
	}

	detour := standardPlan(view, service)
	detour.Transfers[0].PathWarehouseIDs = []string{"W2", "W3", "W1"}
	detour.Transfers[0].CostKopecks = 450
	detour.Transfers[0].DurationMinutes = 180
	if _, err := service.Dispatch(detour); err == nil {
		t.Fatal("ожидалась ошибка отсутствующего маршрута")
	} else {
		assertCode(t, err, CodeStalePlan)
	}
}

func TestDispatchRejectsInsufficientStock(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	plan := standardPlan(view, service)
	plan.LocalHolds = nil
	plan.Transfers[0].Items = []ItemQuantity{{SKU: "A", Quantity: 5}}
	plan.Transfers[0].CostKopecks = 500
	if _, err := service.Dispatch(plan); err == nil {
		t.Fatal("ожидалась ошибка нехватки остатка")
	} else {
		assertCode(t, err, CodeStalePlan)
	}
	assertStock(t, view, "W1", "A", 2, 0, 0)
}

func TestReceiveShipmentCompletesReservation(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	result, err := service.Dispatch(standardPlan(view, service))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	fromA := findShipment(t, result.Shipments, "W2")
	fromB := findShipment(t, result.Shipments, "W3")

	received, version, err := service.ReceiveShipment(fromA.ID)
	if err != nil {
		t.Fatalf("ReceiveShipment: %v", err)
	}
	if received.Status != ShipmentReceived || version != "3" {
		t.Fatalf("неожиданный результат приёмки: %+v версия %s", received, version)
	}
	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, state, "W1", "A", 5, 0, 5)
	if state.Requests[0].Status != StatusWaitingDelivery {
		t.Fatalf("ожидался статус waiting_delivery, получен %s", state.Requests[0].Status)
	}
	assertInvariants(t, service)

	_, version, err = service.ReceiveShipment(fromB.ID)
	if err != nil {
		t.Fatalf("ReceiveShipment: %v", err)
	}
	if version != "4" {
		t.Fatalf("ожидалась версия 4, получена %s", version)
	}
	state, err = service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, state, "W1", "A", 5, 5, 0)
	assertStock(t, state, "W1", "B", 4, 4, 0)
	if state.Requests[0].Status != StatusReserved {
		t.Fatalf("ожидался статус reserved, получен %s", state.Requests[0].Status)
	}
	assertInvariants(t, service)

	repeated, repeatedVersion, err := service.ReceiveShipment(fromB.ID)
	if err != nil {
		t.Fatalf("повторная приёмка: %v", err)
	}
	if repeated.Status != ShipmentReceived || repeatedVersion != version {
		t.Fatalf("повторная приёмка изменила перевозку: %+v версия %s", repeated, repeatedVersion)
	}
	state, err = service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, state, "W1", "A", 5, 5, 0)
	assertStock(t, state, "W1", "B", 4, 4, 0)
	assertInvariants(t, service)
}

func TestReceiveUnknownShipment(t *testing.T) {
	service := newTestService(t)
	mustImport(t, service, standardDataset())
	if _, _, err := service.ReceiveShipment("missing"); err == nil {
		t.Fatal("ожидалась ошибка неизвестной перевозки")
	} else {
		assertCode(t, err, CodeShipmentNotFound)
	}
}

func TestCancelRequestReleasesHoldsAndGoodsArriveFree(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	result, err := service.Dispatch(standardPlan(view, service))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	fromA := findShipment(t, result.Shipments, "W2")
	fromB := findShipment(t, result.Shipments, "W3")

	cancelled, err := service.CancelRequest("R1", state.Version)
	if err != nil {
		t.Fatalf("CancelRequest: %v", err)
	}
	if cancelled.Requests[0].Status != StatusCancelled {
		t.Fatalf("ожидался статус cancelled, получен %s", cancelled.Requests[0].Status)
	}
	assertStock(t, cancelled, "W1", "A", 2, 0, 0)
	assertInvariants(t, service)

	if _, _, err := service.ReceiveShipment(fromA.ID); err != nil {
		t.Fatalf("ReceiveShipment: %v", err)
	}
	if _, _, err := service.ReceiveShipment(fromB.ID); err != nil {
		t.Fatalf("ReceiveShipment: %v", err)
	}
	final, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, final, "W1", "A", 5, 0, 0)
	assertStock(t, final, "W1", "B", 4, 0, 0)
	assertInvariants(t, service)
}

func TestCancelRequestRejectsReservedAndStaleVersion(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	if _, err := service.CancelRequest("R1", "0"); err == nil {
		t.Fatal("ожидалась ошибка устаревшей версии")
	} else {
		assertCode(t, err, CodeStaleVersion)
	}
	if _, err := service.CancelRequest("missing", view.Version); err == nil {
		t.Fatal("ожидалась ошибка неизвестной заявки")
	} else {
		assertCode(t, err, CodeRequestNotFound)
	}
}

func TestMultiImportKeepsShipmentsInTransit(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	if _, err := service.Dispatch(standardPlan(view, service)); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	before, err := service.Shipments(string(ShipmentInTransit), "")
	if err != nil || len(before) == 0 {
		t.Fatalf("нет перевозок в пути: %v, %v", before, err)
	}
	extra := Dataset{
		Warehouses: []Warehouse{{ID: "W4", Name: "Дополнительный склад"}},
		Requests:   []Request{{ID: "R4", WarehouseID: "W4", Priority: 1, Items: []ItemQuantity{{SKU: "ONT", Quantity: 2}}}},
	}
	updated := mustImport(t, service, extra)
	after, err := service.Shipments(string(ShipmentInTransit), "")
	if err != nil || len(after) != len(before) || after[0].ID != before[0].ID || updated.DatasetID != view.DatasetID ||
		len(updated.Warehouses) != len(view.Warehouses)+1 || len(updated.Requests) != len(view.Requests)+1 {
		t.Fatalf("импорт изменил перевозки или не добавил данные: %+v, %v", updated, err)
	}
}

func TestSnapshotContainsFreeStockAndWaitingRequests(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())

	snapshot, err := service.Snapshot(view.DatasetID, "R1")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snapshot.RequestID != "R1" || snapshot.Version != view.Version {
		t.Fatalf("неожиданный снимок: %+v", snapshot)
	}
	if len(snapshot.WaitingRequests) != 1 || len(snapshot.Routes) != 2 || len(snapshot.Warehouses) != 3 {
		t.Fatalf("неполный снимок: %+v", snapshot)
	}
	if len(snapshot.FreeStock) != 3 {
		t.Fatalf("ожидалось 3 позиции свободного остатка, получено %d", len(snapshot.FreeStock))
	}
	for _, item := range snapshot.FreeStock {
		if item.Free() <= 0 {
			t.Fatalf("в снимок попал нулевой остаток: %+v", item)
		}
	}
	if _, err := service.Snapshot("other", "R1"); err == nil {
		t.Fatal("ожидалась ошибка чужого набора")
	} else {
		assertCode(t, err, CodeStalePlan)
	}
	if _, err := service.Snapshot(view.DatasetID, "missing"); err == nil {
		t.Fatal("ожидалась ошибка неизвестной заявки")
	} else {
		assertCode(t, err, CodeRequestNotFound)
	}
}

func TestDispatchByPlanIDReturnsStoredShipments(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	if _, err := service.Dispatch(standardPlan(view, service)); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	result, err := service.DispatchByPlanID("PLAN-1")
	if err != nil {
		t.Fatalf("DispatchByPlanID: %v", err)
	}
	if len(result.Shipments) != 2 {
		t.Fatalf("ожидалось 2 перевозки, получено %d", len(result.Shipments))
	}
	if _, err := service.DispatchByPlanID("missing"); err == nil {
		t.Fatal("ожидалась ошибка неизвестного плана")
	} else {
		assertCode(t, err, CodeNotFound)
	}
}

func TestConcurrentDispatchOnlyOneSucceeds(t *testing.T) {
	service := newTestService(t)
	dataset := Dataset{
		Warehouses: []Warehouse{
			{ID: "W1", Name: "Склад назначения"},
			{ID: "W2", Name: "Донор"},
		},
		Stock: []StockItem{
			{WarehouseID: "W2", SKU: "A", OnHand: 3},
		},
		Requests: []Request{
			{ID: "R1", WarehouseID: "W1", Priority: 1, Items: []ItemQuantity{{SKU: "A", Quantity: 3}}},
			{ID: "R2", WarehouseID: "W1", Priority: 2, Items: []ItemQuantity{{SKU: "A", Quantity: 3}}},
		},
		Routes: []Route{
			{FromWarehouseID: "W2", ToWarehouseID: "W1", CostPerUnitKopecks: 100, DurationMinutes: 30},
		},
	}
	view := mustImport(t, service, dataset)

	planFor := func(planID, requestID string) DispatchPlan {
		return DispatchPlan{
			PlanID:    planID,
			DatasetID: view.DatasetID,
			Version:   view.Version,
			RequestID: requestID,
			ExpiresAt: service.now().Add(10 * time.Minute),
			Transfers: []Transfer{{
				FromWarehouseID: "W2",
				ToWarehouseID:   "W1",
				Items:           []ItemQuantity{{SKU: "A", Quantity: 3}},
				CostKopecks:     300,
				DurationMinutes: 30,
			}},
		}
	}

	var wait sync.WaitGroup
	results := make([]error, 2)
	for index, plan := range []DispatchPlan{planFor("PLAN-A", "R1"), planFor("PLAN-B", "R2")} {
		wait.Add(1)
		go func(index int, plan DispatchPlan) {
			defer wait.Done()
			_, results[index] = service.Dispatch(plan)
		}(index, plan)
	}
	wait.Wait()

	successes := 0
	for _, err := range results {
		if err == nil {
			successes++
			continue
		}
		if CodeOf(err) != CodeStalePlan && CodeOf(err) != CodeRequestNotWaiting {
			t.Fatalf("неожиданная ошибка конкурентной отправки: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("ожидалась одна успешная отправка, получено %d", successes)
	}
	state, err := service.StateView()
	if err != nil {
		t.Fatalf("StateView: %v", err)
	}
	assertStock(t, state, "W2", "A", 0, 0, 0)
	assertInvariants(t, service)

	shipments, err := service.Shipments(string(ShipmentInTransit), "")
	if err != nil {
		t.Fatalf("Shipments: %v", err)
	}
	if len(shipments) != 1 {
		t.Fatalf("ожидалась одна перевозка, получено %d", len(shipments))
	}
}

func TestShipmentsFilterByStatusAndWarehouse(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	result, err := service.Dispatch(standardPlan(view, service))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	inTransit, err := service.Shipments(string(ShipmentInTransit), "W2")
	if err != nil {
		t.Fatalf("Shipments: %v", err)
	}
	if len(inTransit) != 1 || inTransit[0].ID != findShipment(t, result.Shipments, "W2").ID {
		t.Fatalf("неожиданная выборка перевозок: %+v", inTransit)
	}
	received, err := service.Shipments(string(ShipmentReceived), "")
	if err != nil {
		t.Fatalf("Shipments: %v", err)
	}
	if len(received) != 0 {
		t.Fatalf("ожидалась пустая выборка, получено %d", len(received))
	}
	if _, err := service.Shipments("unknown", ""); err == nil {
		t.Fatal("ожидалась ошибка статуса")
	} else {
		assertCode(t, err, CodeValidationFailed)
	}
}

func TestMultiImportKeepsReceivedShipmentHistory(t *testing.T) {
	service := newTestService(t)
	view := mustImport(t, service, standardDataset())
	result, err := service.Dispatch(standardPlan(view, service))
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	for _, shipment := range result.Shipments {
		if _, _, err := service.ReceiveShipment(shipment.ID); err != nil {
			t.Fatalf("ReceiveShipment: %v", err)
		}
	}

	reimported := mustImport(t, service, standardDataset())
	if reimported.Version != "4" {
		t.Fatalf("повторный импорт изменил состояние: версия %s", reimported.Version)
	}
	received, err := service.Shipments(string(ShipmentReceived), "")
	if err != nil {
		t.Fatalf("Shipments: %v", err)
	}
	if len(received) != len(result.Shipments) {
		t.Fatalf("история перевозок потеряна: %d из %d", len(received), len(result.Shipments))
	}
	if _, err := service.DispatchByPlanID("PLAN-1"); err != nil {
		t.Fatalf("идемпотентность плана потеряна: %v", err)
	}
}

func TestTransitPathIsNormalizedAndCostVerified(t *testing.T) {
	service := newTestService(t)
	dataset := Dataset{
		Warehouses: []Warehouse{
			{ID: "W1", Name: "Склад назначения"},
			{ID: "W2", Name: "Донор"},
			{ID: "W3", Name: "Транзит"},
		},
		Stock: []StockItem{{WarehouseID: "W2", SKU: "A", OnHand: 4}},
		Requests: []Request{
			{ID: "R1", WarehouseID: "W1", Priority: 1, Items: []ItemQuantity{{SKU: "A", Quantity: 4}}},
		},
		Routes: []Route{
			{FromWarehouseID: "W2", ToWarehouseID: "W3", CostPerUnitKopecks: 10, DurationMinutes: 30},
			{FromWarehouseID: "W3", ToWarehouseID: "W1", CostPerUnitKopecks: 20, DurationMinutes: 45},
		},
	}
	view := mustImport(t, service, dataset)

	plan := DispatchPlan{
		PlanID:    "PLAN-T",
		DatasetID: view.DatasetID,
		Version:   view.Version,
		RequestID: "R1",
		ExpiresAt: service.now().Add(time.Minute),
		Transfers: []Transfer{{
			FromWarehouseID:  "W2",
			ToWarehouseID:    "W1",
			PathWarehouseIDs: []string{"W3"},
			Items:            []ItemQuantity{{SKU: "A", Quantity: 4}},
			CostKopecks:      120,
			DurationMinutes:  75,
		}},
	}
	result, err := service.Dispatch(plan)
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(result.Shipments) != 1 {
		t.Fatalf("ожидалась одна перевозка, получено %d", len(result.Shipments))
	}
	shipment := result.Shipments[0]
	if len(shipment.PathWarehouseIDs) != 3 || shipment.PathWarehouseIDs[1] != "W3" {
		t.Fatalf("путь не нормализован: %+v", shipment.PathWarehouseIDs)
	}
	if shipment.CostKopecks != 120 {
		t.Fatalf("неожиданная стоимость: %d", shipment.CostKopecks)
	}
	assertInvariants(t, service)
}

func TestUnhandledInternalErrorKeepsCode(t *testing.T) {
	err := errors.New("boom")
	if CodeOf(err) != CodeInternal {
		t.Fatalf("ожидался код %s, получен %s", CodeInternal, CodeOf(err))
	}
}
