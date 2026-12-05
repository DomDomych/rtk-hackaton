package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func NewHandler(service *inventory.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /api/inventory/healthz", health)
	mux.HandleFunc("POST /api/inventory/import", notImplemented)
	mux.HandleFunc("POST /api/inventory/multi/import", handleMultiImport(service))
	mux.HandleFunc("GET /api/inventory/state", handleState(service))
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel-reservation", notImplemented)
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel", handleCancelRequest(service))
	mux.HandleFunc("GET /api/inventory/export", notImplemented)
	mux.HandleFunc("GET /api/inventory/warehouses", handleWarehouses(service))
	mux.HandleFunc("POST /api/inventory/warehouses", handleCreateWarehouse(service))
	mux.HandleFunc("POST /api/inventory/warehouses/{warehouseId}/stock-receipts", handleStockReceipt(service))
	mux.HandleFunc("GET /api/inventory/routes", handleRoutes(service))
	mux.HandleFunc("PUT /api/inventory/routes/{fromId}/{toId}", handlePutRoute(service))
	mux.HandleFunc("GET /api/inventory/shipments", handleShipments(service))
	mux.HandleFunc("POST /api/inventory/shipments/{shipmentId}/receive", handleReceiveShipment(service))
	return jsonErrors(mux)
}

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header {
	return b.header
}

func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *bufferedResponse) Write(data []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(data)
}

func jsonErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buffered := &bufferedResponse{header: make(http.Header)}
		next.ServeHTTP(buffered, r)
		status := buffered.status
		if status == 0 {
			status = http.StatusOK
		}
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
			if !strings.HasPrefix(strings.TrimSpace(buffered.body.String()), "{") {
				code := inventory.CodeNotFound
				message := "Эндпоинт не найден"
				if status == http.StatusMethodNotAllowed {
					code = inventory.CodeMethodNotAllowed
					message = "Метод не поддерживается"
				}
				writeJSON(w, status, errorResponse{Error: errorBody{
					Code:      code,
					Message:   message,
					RequestID: requestID(r),
				}})
				return
			}
		}
		for key, values := range buffered.header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write(buffered.body.Bytes())
	})
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	_ = json.NewEncoder(w).Encode(map[string]map[string]string{
		"error": {
			"code":      "NOT_IMPLEMENTED",
			"message":   "Эндпоинт ещё не реализован",
			"requestId": r.Header.Get("X-Request-ID"),
		},
	})
}
