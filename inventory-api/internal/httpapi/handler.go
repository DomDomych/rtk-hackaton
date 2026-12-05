package httpapi

import (
	"encoding/json"
	"net/http"
)

func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /api/inventory/healthz", health)
	mux.HandleFunc("POST /api/inventory/import", notImplemented)
	mux.HandleFunc("POST /api/inventory/multi/import", notImplemented)
	mux.HandleFunc("GET /api/inventory/state", notImplemented)
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel-reservation", notImplemented)
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel", notImplemented)
	mux.HandleFunc("GET /api/inventory/export", notImplemented)
	mux.HandleFunc("GET /api/inventory/warehouses", notImplemented)
	mux.HandleFunc("POST /api/inventory/warehouses", notImplemented)
	mux.HandleFunc("POST /api/inventory/warehouses/{warehouseId}/stock-receipts", notImplemented)
	mux.HandleFunc("GET /api/inventory/routes", notImplemented)
	mux.HandleFunc("PUT /api/inventory/routes/{fromId}/{toId}", notImplemented)
	mux.HandleFunc("GET /api/inventory/shipments", notImplemented)
	mux.HandleFunc("POST /api/inventory/shipments/{shipmentId}/receive", notImplemented)
	return mux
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
