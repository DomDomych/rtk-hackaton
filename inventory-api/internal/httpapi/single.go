package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"

	"rtk-hackaton/inventory-api/internal/fileformat"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/reservation"
)

func handleImport(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := requireJSON(r); err != nil {
			writeImportError(w, r, err)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, officialImportBodyLimit))
		if err != nil {
			var limit *http.MaxBytesError
			code, message := inventory.CodeInvalidRequest, "Не удалось прочитать файл"
			if errors.As(err, &limit) {
				code, message = inventory.CodePayloadTooLarge, "Размер запроса превышен"
			}
			writeServiceError(w, r, &inventory.Error{Code: code, Message: message})
			return
		}
		dataset, err := fileformat.Parse(raw)
		if err != nil {
			detail := err
			var validation fileformat.ValidationError
			if errors.As(err, &validation) && validation.Cause != nil {
				detail = validation.Cause
			}
			writeError(w, r, inventory.CodeValidationFailed, err.Error(), detail)
			return
		}
		view, err := service.WithContext(r.Context()).ImportSingle(dataset)
		if err != nil {
			writeImportError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleCancelReservation(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request cancelRequest
		if err := decodeBody(w, r, 4096, &request); err != nil {
			writeServiceError(w, r, err)
			return
		}
		view, err := service.WithContext(r.Context()).CancelReservation(r.PathValue("requestId"), request.ExpectedVersion)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(view))
	}
}

func handleExport(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view, err := service.WithContext(r.Context()).StateView()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		if view.DatasetID == "" {
			writeServiceError(w, r, &inventory.Error{Code: datasetNotFound})
			return
		}
		warehouse := r.URL.Query().Get("warehouseId")
		if warehouse != "" {
			if warehouse != inventory.DefaultWarehouse {
				writeServiceError(w, r, &inventory.Error{Code: inventory.CodeInvalidRequest})
				return
			}
			if !slices.ContainsFunc(view.Warehouses, func(item inventory.Warehouse) bool { return item.ID == warehouse }) {
				writeServiceError(w, r, &inventory.Error{Code: inventory.CodeWarehouseNotFound})
				return
			}
		}
		if warehouse == "" && (view.Mode != inventory.ModeSingle || len(view.Warehouses) != 1 || view.Warehouses[0].ID != inventory.DefaultWarehouse) {
			writeJSONAttachment(w, "reservation-result.json", toStateView(view))
			return
		}
		result := fileformat.Result{FreeStock: make(map[string]int64), Requests: make([]fileformat.ResultRequest, 0, len(view.Requests))}
		for _, position := range view.Stock {
			if position.WarehouseID == inventory.DefaultWarehouse {
				result.FreeStock[position.SKU] = position.Free()
			}
		}
		for _, request := range view.Requests {
			if request.WarehouseID != inventory.DefaultWarehouse {
				continue
			}
			shortages := make(map[string]int64, len(request.Shortages))
			for _, item := range request.Shortages {
				shortages[item.SKU] = item.Quantity
			}
			result.Requests = append(result.Requests, fileformat.ResultRequest{ID: request.ID, Status: string(request.Status), Shortages: shortages})
		}
		slices.SortFunc(result.Requests, func(a, b fileformat.ResultRequest) int {
			return reservation.CompareRequestIDs(a.ID, b.ID)
		})
		writeJSONAttachment(w, "reservation-result.json", result)
	}
}

func writeJSONAttachment(w http.ResponseWriter, filename string, value any) {
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("Content-Type", "application/json")
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}
