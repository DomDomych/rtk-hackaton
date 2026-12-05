package httpapi

import (
	"net/http"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func handleWarehouses(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		warehouses, err := service.WithContext(r.Context()).Warehouses()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		response := warehousesResponse{Warehouses: make([]warehouseDTO, 0, len(warehouses))}
		for _, warehouse := range warehouses {
			response.Warehouses = append(response.Warehouses, toWarehouseDTO(warehouse))
		}
		writeJSON(w, http.StatusOK, response)
	}
}

func handleCreateWarehouse(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request createWarehouseRequest
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		warehouse, version, err := service.WithContext(r.Context()).CreateWarehouse(request.ID, request.Name, request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, warehouseResponse{
			Warehouse: toWarehouseDTO(warehouse),
			Version:   version,
		})
	}
}

func handleRoutes(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		routes, err := service.WithContext(r.Context()).Routes()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		response := routesResponse{Routes: make([]routeDTO, 0, len(routes))}
		for _, route := range routes {
			response.Routes = append(response.Routes, toRouteDTO(route))
		}
		writeJSON(w, http.StatusOK, response)
	}
}

func handlePutRoute(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request putRouteRequest
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		if request.CostPerUnitKopecks == nil || request.DurationMinutes == nil {
			writeServiceError(w, r, &inventory.Error{
				Code:    inventory.CodeValidationFailed,
				Message: "costPerUnitKopecks и durationMinutes обязательны",
			})
			return
		}
		route := inventory.Route{
			FromWarehouseID:    r.PathValue("fromId"),
			ToWarehouseID:      r.PathValue("toId"),
			CostPerUnitKopecks: *request.CostPerUnitKopecks,
			DurationMinutes:    *request.DurationMinutes,
		}
		scoped := service.WithContext(r.Context())
		var stored inventory.Route
		var version string
		var err error
		switch {
		case request.CreateOnly && request.FromWarehouseID == nil && request.ToWarehouseID == nil:
			stored, version, err = scoped.CreateRoute(route, request.ExpectedVersion)
		case request.CreateOnly:
			err = &inventory.Error{Code: inventory.CodeValidationFailed, Message: "Для нового маршрута склады задаются в URL"}
		case request.FromWarehouseID == nil && request.ToWarehouseID == nil:
			stored, version, err = scoped.PutRoute(route, request.ExpectedVersion)
		case request.FromWarehouseID == nil || request.ToWarehouseID == nil:
			err = &inventory.Error{Code: inventory.CodeValidationFailed, Message: "Для изменения укажите оба склада"}
		default:
			from, to := route.FromWarehouseID, route.ToWarehouseID
			route.FromWarehouseID, route.ToWarehouseID = *request.FromWarehouseID, *request.ToWarehouseID
			stored, version, err = scoped.EditRoute(from, to, route, request.ExpectedVersion)
		}
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, routeResponse{Route: toRouteDTO(stored), Version: version})
	}
}

func handleStockReceipt(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request stockReceiptRequest
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		view, err := service.WithContext(r.Context()).ReceiveStock(r.PathValue("warehouseId"), fromItemDTOs(request.Items), request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleAddStockMaterial(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Name            string `json:"name"`
			OnHand          int64  `json:"onHand"`
			ExpectedVersion string `json:"expectedVersion"`
		}
		if err := decodeBody(w, r, 4096, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		view, err := service.WithContext(r.Context()).AddStockMaterial(r.PathValue("warehouseId"), request.Name, request.OnHand, request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, toStateView(view))
	}
}

func handleSetStock(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request setStockRequest
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		if request.OnHand == nil {
			writeServiceError(w, r, &inventory.Error{Code: inventory.CodeValidationFailed, Message: "Укажите количество"})
			return
		}
		view, err := service.WithContext(r.Context()).SetStock(r.PathValue("warehouseId"), r.PathValue("sku"), *request.OnHand, request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleShipments(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		shipments, err := service.WithContext(r.Context()).Shipments(query.Get("status"), query.Get("warehouseId"))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		response := shipmentsResponse{Shipments: make([]shipmentDTO, 0, len(shipments))}
		for _, shipment := range shipments {
			response.Shipments = append(response.Shipments, toShipmentDTO(shipment))
		}
		writeJSON(w, http.StatusOK, response)
	}
}

func handleReceiveShipment(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		shipment, version, err := service.WithContext(r.Context()).ReceiveShipment(r.PathValue("shipmentId"))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, shipmentResponse{
			Shipment: toShipmentDTO(shipment),
			Version:  version,
		})
	}
}

func handleCancelRequest(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request cancelRequest
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		view, err := service.WithContext(r.Context()).CancelRequest(r.PathValue("requestId"), request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleCreateRequest(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request createRequestBody
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		fresh := make([]inventory.NewRequestItem, 0, len(request.NewItems))
		for _, item := range request.NewItems {
			fresh = append(fresh, inventory.NewRequestItem{Name: item.Name, Quantity: item.Quantity, InitialStock: item.InitialStock})
		}
		view, err := service.WithContext(r.Context()).CreateRequestWithMaterials(inventory.Request{
			ID: request.ID, WarehouseID: request.WarehouseID, Priority: request.Priority, Items: fromItemDTOs(request.Items),
		}, fresh, request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, toStateView(view))
	}
}

func handleCompleteRequest(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request cancelRequest
		if err := decodeBody(w, r, defaultBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		view, err := service.WithContext(r.Context()).CompleteRequest(r.PathValue("requestId"), request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleExportRequests(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view, err := service.WithContext(r.Context()).StateView()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		response := toStateView(view)
		writeJSONAttachment(w, "requests.json", struct {
			DatasetID  string               `json:"datasetId"`
			Version    string               `json:"version"`
			Warehouses []warehouseDTO       `json:"warehouses"`
			Materials  []inventory.Material `json:"materials"`
			Requests   []requestDTO         `json:"requests"`
		}{response.DatasetID, response.Version, response.Warehouses, response.Materials, response.Requests})
	}
}

func handleMultiImport(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request multiImportRequest
		if err := decodeBody(w, r, importBodyLimit, &request); err != nil {
			writeImportError(w, r, err)
			return
		}
		dataset, err := request.dataset()
		if err != nil {
			writeImportError(w, r, err)
			return
		}
		view, err := service.WithContext(r.Context()).MultiImport(dataset)
		if err != nil {
			writeImportError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleState(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view, err := service.WithContext(r.Context()).StateView()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}
