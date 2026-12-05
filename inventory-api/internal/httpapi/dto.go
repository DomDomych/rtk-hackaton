package httpapi

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"rtk-hackaton/inventory-api/internal/inventory"
)

type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"requestId"`
}

type warehouseDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type warehousesResponse struct {
	Warehouses []warehouseDTO `json:"warehouses"`
}

type warehouseResponse struct {
	Warehouse warehouseDTO `json:"warehouse"`
	Version   string       `json:"version"`
}

type createWarehouseRequest struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ExpectedVersion string `json:"expectedVersion"`
}

type itemDTO struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

type requestDTO struct {
	CreatedAt   time.Time `json:"createdAt,omitzero"`
	ID          string    `json:"id"`
	WarehouseID string    `json:"warehouseId"`
	Priority    int32     `json:"priority"`
	Status      string    `json:"status"`
	Items       []itemDTO `json:"items"`
	Shortages   []itemDTO `json:"shortages"`
}

type stockDTO struct {
	WarehouseID string `json:"warehouseId"`
	SKU         string `json:"sku"`
	OnHand      int64  `json:"onHand"`
	Reserved    int64  `json:"reserved"`
	Held        int64  `json:"held"`
	Free        int64  `json:"free"`
}

type stateViewDTO struct {
	ImportReport *inventory.ImportReport `json:"importReport,omitempty"`
	Materials    []inventory.Material    `json:"materials"`
	DatasetID    string                  `json:"datasetId"`
	Version      string                  `json:"version"`
	Mode         string                  `json:"mode"`
	Warehouses   []warehouseDTO          `json:"warehouses"`
	Requests     []requestDTO            `json:"requests"`
	Stock        []stockDTO              `json:"stock"`
}

type routeDTO struct {
	FromWarehouseID    string `json:"fromWarehouseId"`
	ToWarehouseID      string `json:"toWarehouseId"`
	CostPerUnitKopecks int64  `json:"costPerUnitKopecks"`
	DurationMinutes    int64  `json:"durationMinutes"`
}

type routesResponse struct {
	Routes []routeDTO `json:"routes"`
}

type routeResponse struct {
	Route   routeDTO `json:"route"`
	Version string   `json:"version"`
}

type putRouteRequest struct {
	CreateOnly         bool    `json:"createOnly,omitempty"`
	FromWarehouseID    *string `json:"fromWarehouseId"`
	ToWarehouseID      *string `json:"toWarehouseId"`
	CostPerUnitKopecks *int64  `json:"costPerUnitKopecks"`
	DurationMinutes    *int64  `json:"durationMinutes"`
	ExpectedVersion    string  `json:"expectedVersion"`
}

type stockReceiptRequest struct {
	Items           []itemDTO `json:"items"`
	ExpectedVersion string    `json:"expectedVersion"`
}

type setStockRequest struct {
	OnHand          *int64 `json:"onHand"`
	ExpectedVersion string `json:"expectedVersion"`
}

type createRequestBody struct {
	ID              string       `json:"id"`
	WarehouseID     string       `json:"warehouseId"`
	Priority        int32        `json:"priority"`
	Items           []itemDTO    `json:"items"`
	NewItems        []newItemDTO `json:"newItems"`
	ExpectedVersion string       `json:"expectedVersion"`
}

type newItemDTO struct {
	InitialStock *int64 `json:"initialStock,omitempty"`
	Name         string `json:"name"`
	Quantity     int64  `json:"quantity"`
}

type shipmentDTO struct {
	ID                string    `json:"id"`
	PlanID            string    `json:"planId"`
	RequestID         string    `json:"requestId"`
	FromWarehouseID   string    `json:"fromWarehouseId"`
	ToWarehouseID     string    `json:"toWarehouseId"`
	PathWarehouseIDs  []string  `json:"pathWarehouseIds"`
	Items             []itemDTO `json:"items"`
	CostKopecks       int64     `json:"costKopecks"`
	ExpectedArrivalAt string    `json:"expectedArrivalAt"`
	Status            string    `json:"status"`
}

type shipmentsResponse struct {
	Shipments []shipmentDTO `json:"shipments"`
}

type shipmentResponse struct {
	Shipment shipmentDTO `json:"shipment"`
	Version  string      `json:"version"`
}

type cancelRequest struct {
	ExpectedVersion string `json:"expectedVersion"`
}

type multiImportRequest struct {
	DatasetID  string               `json:"datasetId"`
	Version    string               `json:"version"`
	Materials  []inventory.Material `json:"materials"`
	Warehouses []warehouseDTO       `json:"warehouses"`
	Stock      []importStock        `json:"stock"`
	Requests   []importRequest      `json:"requests"`
	Routes     []routeDTO           `json:"routes"`
}

type importStock struct {
	WarehouseID string `json:"warehouseId"`
	SKU         string `json:"sku"`
	OnHand      *int64 `json:"onHand"`
	Quantity    *int64 `json:"quantity"`
}

type importRequest struct {
	CreatedAt   time.Time       `json:"createdAt,omitzero"`
	Status      string          `json:"status"`
	Shortages   []itemDTO       `json:"shortages"`
	ID          string          `json:"id"`
	WarehouseID string          `json:"warehouseId"`
	Priority    int32           `json:"priority"`
	Items       json.RawMessage `json:"items"`
}

func toWarehouseDTO(warehouse inventory.Warehouse) warehouseDTO {
	return warehouseDTO{ID: warehouse.ID, Name: warehouse.Name}
}

func toItemDTOs(items []inventory.ItemQuantity) []itemDTO {
	values := make([]itemDTO, 0, len(items))
	for _, item := range items {
		values = append(values, itemDTO{SKU: item.SKU, Quantity: item.Quantity})
	}
	return values
}

func fromItemDTOs(items []itemDTO) []inventory.ItemQuantity {
	values := make([]inventory.ItemQuantity, 0, len(items))
	for _, item := range items {
		values = append(values, inventory.ItemQuantity{SKU: item.SKU, Quantity: item.Quantity})
	}
	return values
}

func toStateView(view inventory.StateView) stateViewDTO {
	result := stateViewDTO{
		ImportReport: view.ImportReport,
		Materials:    view.Materials,
		DatasetID:    view.DatasetID,
		Version:      view.Version,
		Mode:         view.Mode,
		Warehouses:   make([]warehouseDTO, 0, len(view.Warehouses)),
		Requests:     make([]requestDTO, 0, len(view.Requests)),
		Stock:        make([]stockDTO, 0, len(view.Stock)),
	}
	for _, warehouse := range view.Warehouses {
		result.Warehouses = append(result.Warehouses, toWarehouseDTO(warehouse))
	}
	for _, request := range view.Requests {
		result.Requests = append(result.Requests, requestDTO{
			ID:          request.ID,
			CreatedAt:   request.CreatedAt,
			WarehouseID: request.WarehouseID,
			Priority:    request.Priority,
			Status:      string(request.Status),
			Items:       toItemDTOs(request.Items),
			Shortages:   toItemDTOs(request.Shortages),
		})
	}
	for _, item := range view.Stock {
		result.Stock = append(result.Stock, toStockDTO(item))
	}
	return result
}

func toStockDTO(item inventory.StockItem) stockDTO {
	return stockDTO{
		WarehouseID: item.WarehouseID,
		SKU:         item.SKU,
		OnHand:      item.OnHand,
		Reserved:    item.Reserved,
		Held:        item.Held,
		Free:        item.Free(),
	}
}

func toRouteDTO(route inventory.Route) routeDTO {
	return routeDTO{
		FromWarehouseID:    route.FromWarehouseID,
		ToWarehouseID:      route.ToWarehouseID,
		CostPerUnitKopecks: route.CostPerUnitKopecks,
		DurationMinutes:    route.DurationMinutes,
	}
}

func toShipmentDTO(shipment inventory.Shipment) shipmentDTO {
	path := shipment.PathWarehouseIDs
	if len(path) == 0 {
		path = []string{shipment.FromWarehouseID, shipment.ToWarehouseID}
	}
	return shipmentDTO{
		ID:                shipment.ID,
		PlanID:            shipment.PlanID,
		RequestID:         shipment.RequestID,
		FromWarehouseID:   shipment.FromWarehouseID,
		ToWarehouseID:     shipment.ToWarehouseID,
		PathWarehouseIDs:  path,
		Items:             toItemDTOs(shipment.Items),
		CostKopecks:       shipment.CostKopecks,
		ExpectedArrivalAt: shipment.ExpectedArrivalAt.UTC().Format(time.RFC3339),
		Status:            string(shipment.Status),
	}
}

func (request multiImportRequest) dataset() (inventory.Dataset, error) {
	counts := inventory.MultiImportCounts{
		Warehouses: len(request.Warehouses), Materials: len(request.Materials), Stock: len(request.Stock),
		Requests: len(request.Requests), Routes: len(request.Routes),
	}
	if err := counts.Validate(); err != nil {
		return inventory.Dataset{}, err
	}
	dataset := inventory.Dataset{
		Materials:  request.Materials,
		Warehouses: make([]inventory.Warehouse, 0, len(request.Warehouses)),
		Stock:      make([]inventory.StockItem, 0, len(request.Stock)),
		Requests:   make([]inventory.Request, 0, len(request.Requests)),
		Routes:     make([]inventory.Route, 0, len(request.Routes)),
	}
	for _, warehouse := range request.Warehouses {
		dataset.Warehouses = append(dataset.Warehouses, inventory.Warehouse{ID: warehouse.ID, Name: warehouse.Name})
	}
	for _, item := range request.Stock {
		if (item.OnHand == nil) == (item.Quantity == nil) {
			return inventory.Dataset{}, &inventory.Error{Code: inventory.CodeValidationFailed, Message: "Для остатка укажите одно из полей onHand или quantity"}
		}
		quantity := item.OnHand
		if quantity == nil {
			quantity = item.Quantity
		}
		dataset.Stock = append(dataset.Stock, inventory.StockItem{
			WarehouseID: item.WarehouseID,
			SKU:         item.SKU,
			OnHand:      *quantity,
		})
	}
	for _, entry := range request.Requests {
		items, err := importItems(entry.Items)
		if err != nil {
			return inventory.Dataset{}, err
		}
		dataset.Requests = append(dataset.Requests, inventory.Request{
			ID:          entry.ID,
			CreatedAt:   entry.CreatedAt,
			WarehouseID: entry.WarehouseID,
			Priority:    entry.Priority,
			Status:      inventory.StatusWaiting,
			Items:       fromItemDTOs(items),
		})
	}
	for _, route := range request.Routes {
		dataset.Routes = append(dataset.Routes, inventory.Route{
			FromWarehouseID:    route.FromWarehouseID,
			ToWarehouseID:      route.ToWarehouseID,
			CostPerUnitKopecks: route.CostPerUnitKopecks,
			DurationMinutes:    route.DurationMinutes,
		})
	}
	return dataset, nil
}

func importItems(raw json.RawMessage) ([]itemDTO, error) {
	var items []itemDTO
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		var amounts map[string]int64
		if err := json.Unmarshal(raw, &amounts); err == nil {
			for _, sku := range slices.Sorted(maps.Keys(amounts)) {
				items = append(items, itemDTO{SKU: sku, Quantity: amounts[sku]})
			}
			return items, nil
		}
	} else {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&items); err == nil {
			return items, nil
		}
	}
	return nil, &inventory.Error{Code: inventory.CodeValidationFailed, Message: "Некорректный список материалов в заявке"}
}
