package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"rtk-hackaton/inventory-api/internal/fileformat"
	"rtk-hackaton/inventory-api/internal/inventory"
	"rtk-hackaton/reservation"
)

const maxImportBytes = 2 << 20

type handler struct {
	service *inventory.Service
	ping    func(context.Context) error
}

type warehouse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var defaultWarehouse = warehouse{ID: inventory.DefaultWarehouse, Name: "Основной склад"}

type item struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

type requestView struct {
	ID          string `json:"id"`
	WarehouseID string `json:"warehouseId"`
	Priority    int    `json:"priority"`
	Status      string `json:"status"`
	Items       []item `json:"items"`
	Shortages   []item `json:"shortages"`
}

type stockView struct {
	WarehouseID string `json:"warehouseId"`
	SKU         string `json:"sku"`
	OnHand      int64  `json:"onHand"`
	Reserved    int64  `json:"reserved"`
	Held        int64  `json:"held"`
	Free        int64  `json:"free"`
}

type stateView struct {
	DatasetID  string        `json:"datasetId"`
	Version    string        `json:"version"`
	Mode       string        `json:"mode"`
	Warehouses []warehouse   `json:"warehouses"`
	Requests   []requestView `json:"requests"`
	Stock      []stockView   `json:"stock"`
}

func NewHandler(service *inventory.Service, ping func(context.Context) error) http.Handler {
	h := handler{service: service, ping: ping}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("GET /api/inventory/healthz", h.health)
	mux.HandleFunc("POST /api/inventory/import", h.importDataset)
	mux.HandleFunc("GET /api/inventory/state", h.state)
	mux.HandleFunc("POST /api/inventory/requests/{requestId}/cancel-reservation", h.cancel)
	mux.HandleFunc("GET /api/inventory/export", h.export)
	mux.HandleFunc("GET /api/inventory/warehouses", h.warehouses)
	mux.HandleFunc("GET /api/inventory/routes", emptyList("routes"))
	mux.HandleFunc("GET /api/inventory/shipments", emptyList("shipments"))
	for _, pattern := range []string{
		"POST /api/inventory/multi/import",
		"POST /api/inventory/requests/{requestId}/cancel",
		"POST /api/inventory/warehouses",
		"POST /api/inventory/warehouses/{warehouseId}/stock-receipts",
		"PUT /api/inventory/routes/{fromId}/{toId}",
		"POST /api/inventory/shipments/{shipmentId}/receive",
	} {
		mux.HandleFunc(pattern, notImplemented)
	}
	return mux
}

func (h handler) health(w http.ResponseWriter, r *http.Request) {
	if err := h.ping(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Хранилище недоступно")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h handler) importDataset(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImportBytes))
	if err != nil {
		writeBodyError(w, r, err)
		return
	}
	dataset, err := fileformat.Parse(raw)
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "INVALID_IMPORT", err.Error())
		return
	}
	state, err := h.service.Import(r.Context(), dataset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, project(state))
}

func (h handler) state(w http.ResponseWriter, r *http.Request) {
	state, err := h.service.State(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, project(state))
}

func (h handler) cancel(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ExpectedVersion string `json:"expectedVersion"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeBodyError(w, r, err)
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeBodyError(w, r, err)
		return
	}
	if input.ExpectedVersion == "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Укажите expectedVersion")
		return
	}
	state, err := h.service.Cancel(r.Context(), r.PathValue("requestId"), input.ExpectedVersion)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, project(state))
}

func (h handler) export(w http.ResponseWriter, r *http.Request) {
	state, err := h.service.State(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="reservation-result.json"`)
	writeJSON(w, http.StatusOK, fileformat.Export(state.Dataset))
}

func (h handler) warehouses(w http.ResponseWriter, r *http.Request) {
	state, err := h.service.State(r.Context())
	if err != nil && !errors.Is(err, inventory.ErrNoDataset) {
		writeServiceError(w, r, err)
		return
	}
	warehouses := []warehouse{}
	if state.Dataset != nil {
		warehouses = append(warehouses, defaultWarehouse)
	}
	writeJSON(w, http.StatusOK, map[string][]warehouse{"warehouses": warehouses})
}

func emptyList(key string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string][]any{key: {}})
	}
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Многоскладской сценарий ещё не реализован")
}

func project(state inventory.State) stateView {
	dataset := state.Dataset
	view := stateView{
		DatasetID: state.DatasetID, Version: state.Version, Mode: "single",
		Warehouses: []warehouse{defaultWarehouse},
		Requests:   make([]requestView, 0, len(dataset.Requests)), Stock: make([]stockView, 0, len(dataset.Stock)),
	}
	for _, request := range dataset.Requests {
		view.Requests = append(view.Requests, requestView{
			ID: request.ID, WarehouseID: inventory.DefaultWarehouse, Priority: request.Priority, Status: request.Status,
			Items: items(request.Items), Shortages: items(dataset.Shortages(request)),
		})
	}
	for _, sku := range slices.Sorted(maps.Keys(dataset.Stock)) {
		onHand, free := dataset.Stock[sku], dataset.Free[sku]
		view.Stock = append(view.Stock, stockView{WarehouseID: inventory.DefaultWarehouse, SKU: sku, OnHand: onHand, Free: free, Reserved: onHand - free})
	}
	return view
}

func items(amounts map[string]int64) []item {
	result := make([]item, 0, len(amounts))
	for _, sku := range slices.Sorted(maps.Keys(amounts)) {
		result = append(result, item{SKU: sku, Quantity: amounts[sku]})
	}
	return result
}

func writeBodyError(w http.ResponseWriter, r *http.Request, err error) {
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		writeError(w, r, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "Превышен допустимый размер данных")
		return
	}
	writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Ожидается один корректный JSON-объект")
}

func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, inventory.ErrNoDataset):
		writeError(w, r, http.StatusNotFound, "DATASET_NOT_FOUND", "Сначала загрузите набор данных")
	case errors.Is(err, inventory.ErrStaleVersion):
		writeError(w, r, http.StatusConflict, "STALE_VERSION", "Состояние изменилось. Обновите данные")
	case errors.Is(err, reservation.ErrRequestNotFound):
		writeError(w, r, http.StatusNotFound, "REQUEST_NOT_FOUND", "Заявка не найдена")
	case errors.Is(err, reservation.ErrNotReserved):
		writeError(w, r, http.StatusConflict, "NOT_RESERVED", "У заявки нет действующего резерва")
	default:
		slog.Error("inventory operation failed", "request_id", r.Header.Get("X-Request-ID"), "error", err)
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Хранилище недоступно")
	}
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, map[string]map[string]string{
		"error": {"code": code, "message": message, "requestId": r.Header.Get("X-Request-ID")},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
