package httpapi

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func NewHandler(service *inventory.Service, probes ...func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, r *http.Request) {
		if len(probes) != 0 {
			if err := probes[0](r.Context()); err != nil {
				writeError(w, r, inventory.CodeDependencyUnavailable, "", err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /api/inventory/healthz", health)
	mux.HandleFunc("POST /api/inventory/import", handleImport(service))
	mux.HandleFunc("POST /api/inventory/multi/import", handleMultiImport(service))
	mux.HandleFunc("GET /api/inventory/state", handleState(service))
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel-reservation", handleCancelReservation(service))
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel", handleCancelRequest(service))
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/complete", handleCompleteRequest(service))
	mux.HandleFunc("POST /api/inventory/requests", handleCreateRequest(service))
	mux.HandleFunc("GET /api/inventory/requests/export", handleExportRequests(service))
	mux.HandleFunc("GET /api/inventory/export", handleExport(service))
	mux.HandleFunc("GET /api/inventory/warehouses", handleWarehouses(service))
	mux.HandleFunc("POST /api/inventory/warehouses", handleCreateWarehouse(service))
	mux.HandleFunc("POST /api/inventory/warehouses/{warehouseId}/stock-receipts", handleStockReceipt(service))
	mux.HandleFunc("POST /api/inventory/warehouses/{warehouseId}/stock", handleAddStockMaterial(service))
	mux.HandleFunc("PUT /api/inventory/warehouses/{warehouseId}/stock/{sku}", handleSetStock(service))
	mux.HandleFunc("GET /api/inventory/routes", handleRoutes(service))
	mux.HandleFunc("PUT /api/inventory/routes/{fromId}/{toId}", handlePutRoute(service))
	mux.HandleFunc("DELETE /api/inventory/routes/{fromId}/{toId}", handleDeleteRoute(service))
	mux.HandleFunc("GET /api/inventory/materials", handleMaterials(service))
	mux.HandleFunc("POST /api/inventory/materials", handleMaterialWrite(service, false))
	mux.HandleFunc("PUT /api/inventory/materials/{sku}", handleMaterialWrite(service, true))
	mux.HandleFunc("DELETE /api/inventory/materials/{sku}", handleMaterialDelete(service))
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

func jsonErrors(next *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		_, route := next.Handler(r)
		if route == "" {
			route = "unmatched"
		}
		buffered := &bufferedResponse{header: make(http.Header)}
		defer func() {
			status := buffered.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Printf("service=inventory-api request_id=%s method=%s route=%q status=%d duration_ms=%d", r.Header.Get("X-Request-ID"), r.Method, route, status, time.Since(started).Milliseconds())
		}()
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
					if allow := buffered.header.Get("Allow"); allow != "" {
						w.Header().Set("Allow", allow)
					}
				}
				writeServiceError(w, r, &inventory.Error{Code: code, Message: message})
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
