package httpapi

import (
	"net/http"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func handleWarehouses(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		warehouses, err := service.Warehouses()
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
		warehouse, version, err := service.CreateWarehouse(request.ID, request.Name, request.ExpectedVersion)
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
		routes, err := service.Routes()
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
		stored, version, err := service.PutRoute(route, request.ExpectedVersion)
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
		view, err := service.ReceiveStock(r.PathValue("warehouseId"), fromItemDTOs(request.Items), request.ExpectedVersion)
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
		shipments, err := service.Shipments(query.Get("status"), query.Get("warehouseId"))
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
		shipment, version, err := service.ReceiveShipment(r.PathValue("shipmentId"))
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
		view, err := service.CancelRequest(r.PathValue("requestId"), request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleMultiImport(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request multiImportRequest
		if err := decodeBody(w, r, importBodyLimit, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		view, err := service.MultiImport(request.dataset())
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleState(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view, err := service.StateView()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}
