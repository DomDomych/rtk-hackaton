package inventory

import "testing"

func TestEditableWorkspaceRequestLifecycle(t *testing.T) {
	service := newTestService(t)
	_, version, err := service.CreateWarehouse("A", "Главный склад", "0")
	if err != nil {
		t.Fatal(err)
	}
	view, err := service.SetStock("A", "ONT", 4, version)
	if err != nil {
		t.Fatal(err)
	}
	if view.DatasetID == "" {
		t.Fatal("новое рабочее пространство не получило dataset ID")
	}
	view, err = service.CreateRequest(Request{ID: "R1", WarehouseID: "A", Priority: 1, Items: []ItemQuantity{{SKU: "ONT", Quantity: 3}}}, view.Version)
	if err != nil || view.Requests[0].Status != StatusReserved {
		t.Fatalf("создание и резерв: %+v %v", view, err)
	}
	_, err = service.SetStock("A", "ONT", 2, view.Version)
	assertCode(t, err, CodeConflict)
	view, err = service.CancelRequest("R1", view.Version)
	if err != nil || view.Requests[0].Status != StatusCancelled {
		t.Fatalf("отмена резерва: %+v %v", view, err)
	}
	assertStock(t, view, "A", "ONT", 4, 0, 0)
	view, err = service.CreateRequest(Request{ID: "R2", WarehouseID: "A", Priority: 1, Items: []ItemQuantity{{SKU: "ONT", Quantity: 2}}}, view.Version)
	if err != nil {
		t.Fatal(err)
	}
	view, err = service.CompleteRequest("R2", view.Version)
	if err != nil {
		t.Fatal(err)
	}
	assertStock(t, view, "A", "ONT", 2, 0, 0)
	_, err = service.CancelRequest("R2", view.Version)
	assertCode(t, err, CodeRequestNotCancellable)
	view, err = service.SetStock("A", "ONT", 0, view.Version)
	if err != nil || len(view.Stock) != 0 {
		t.Fatalf("удаление свободного материала: %+v %v", view.Stock, err)
	}
	assertInvariants(t, service)
}
