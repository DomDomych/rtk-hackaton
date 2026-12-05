package platform

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"rtk-hackaton/forecast-api/internal/forecast"
)

const historyLimit = 8 << 20
const prefix = "/api/forecast"

var validRequestID = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

type inventoryReader interface {
	Read(context.Context, string) (forecast.Snapshot, error)
}

type API struct {
	Inventory inventoryReader
	History   *Store
	Now       func() time.Time
}

func (a API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(prefix+"/healthz", method(http.MethodGet, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc(prefix+"/history", method(http.MethodGet, a.history))
	mux.HandleFunc(prefix+"/history/import", method(http.MethodPost, a.load))
	mux.HandleFunc(prefix+"/history/demo", method(http.MethodPost, a.demo))
	mux.HandleFunc(prefix+"/purchase-plan", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		a.plan(w, r, false)
	}))
	mux.HandleFunc(prefix+"/purchase-plan/export", method(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		a.plan(w, r, true)
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		problem(w, 404, "NOT_FOUND", "Адрес не найден")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		id := r.Header.Get("X-Request-ID")
		if !validRequestID.MatchString(id) {
			id = rand.Text()
		}
		writer := &loggedResponse{ResponseWriter: w}
		writer.Header().Set("X-Request-ID", id)
		writer.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(writer, r)
		status := writer.status
		if status == 0 {
			status = http.StatusOK
		}
		_, route := mux.Handler(r)
		if route == "" {
			route = "unmatched"
		}
		log.Printf("service=forecast-api request_id=%s method=%s route=%q status=%d duration_ms=%d", id, r.Method, route, status, time.Since(started).Milliseconds())
	})
}

type loggedResponse struct {
	http.ResponseWriter
	status int
}

func (w *loggedResponse) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *loggedResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *loggedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func method(allowed string, handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != allowed {
			w.Header().Set("Allow", allowed)
			problem(w, 405, "METHOD_NOT_ALLOWED", "Метод не поддерживается")
			return
		}
		handle(w, r)
	}
}

type historyView struct {
	Source       string            `json:"source"`
	Revision     string            `json:"revision"`
	Count        int               `json:"count"`
	CurrentMonth string            `json:"currentMonth"`
	Records      []forecast.Record `json:"records"`
}

func (a API) history(w http.ResponseWriter, r *http.Request) {
	warehouse, sku := r.URL.Query().Get("warehouseId"), r.URL.Query().Get("sku")
	history := a.History.Get()
	now := a.Now()
	view := historyView{Source: history.Source, Revision: history.Revision, Count: history.Count, CurrentMonth: now.Format(forecast.MonthLayout), Records: []forecast.Record{}}
	if warehouse != "" || sku != "" {
		if !forecast.ValidID(warehouse) || !forecast.ValidID(sku) {
			problem(w, 400, "INVALID_REQUEST", "Укажите склад и код материала")
			return
		}
		view.Records = history.Records(forecast.Key{WarehouseID: warehouse, SKU: sku}, now)
	}
	writeJSON(w, 200, view, false)
}

func (a API) load(w http.ResponseWriter, r *http.Request) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		problem(w, 415, "UNSUPPORTED_MEDIA_TYPE", "Ожидается файл JSON")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, historyLimit))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			problem(w, 413, "PAYLOAD_TOO_LARGE", "Файл истории должен быть не больше 8 МиБ")
		} else {
			problem(w, 400, "INVALID_REQUEST", "Не удалось прочитать файл истории")
		}
		return
	}
	data, err := decodeHistory(raw, a.Now())
	if err != nil {
		problem(w, 422, "VALIDATION_FAILED", err.Error())
		return
	}
	history, canonical, err := forecast.NewHistory(data)
	if err != nil {
		problem(w, 422, "VALIDATION_FAILED", err.Error())
		return
	}
	snapshot, ok := a.snapshot(w, r)
	if !ok {
		return
	}
	if err := validateReferences(snapshot, data.Records); err != nil {
		problem(w, 422, "VALIDATION_FAILED", err.Error())
		return
	}
	a.save(w, history, canonical)
}

func (a API) demo(w http.ResponseWriter, r *http.Request) {
	snapshot, ok := a.snapshot(w, r)
	if !ok {
		return
	}
	data, err := forecast.Demo(snapshot, a.Now())
	if err != nil {
		problem(w, 422, "VALIDATION_FAILED", err.Error())
		return
	}
	history, raw, err := forecast.NewHistory(data)
	if err != nil {
		problem(w, 422, "VALIDATION_FAILED", err.Error())
		return
	}
	a.save(w, history, raw)
}

func (a API) save(w http.ResponseWriter, history forecast.History, raw []byte) {
	if err := a.History.Replace(history, raw); err != nil {
		log.Printf("request_id=%s history_storage_error=%q", w.Header().Get("X-Request-ID"), err)
		problem(w, 503, "DEPENDENCY_UNAVAILABLE", "Не удалось сохранить историю")
		return
	}
	writeJSON(w, 200, historyView{Source: history.Source, Revision: history.Revision, Count: history.Count,
		CurrentMonth: a.Now().Format(forecast.MonthLayout), Records: []forecast.Record{}}, false)
}

func (a API) snapshot(w http.ResponseWriter, r *http.Request) (forecast.Snapshot, bool) {
	id := w.Header().Get("X-Request-ID")
	snapshot, err := a.Inventory.Read(r.Context(), id)
	if err != nil {
		log.Printf("request_id=%s inventory_error=%q", id, err)
		problem(w, 503, "DEPENDENCY_UNAVAILABLE", "Не удалось получить состояние склада")
		return forecast.Snapshot{}, false
	}
	return snapshot, true
}

func (a API) plan(w http.ResponseWriter, r *http.Request, export bool) {
	values := r.URL.Query()
	options, err := decodeOptions(values)
	if err != nil {
		problem(w, 400, "INVALID_REQUEST", err.Error())
		return
	}
	now := a.Now()
	history := a.History.Get()
	snapshot, ok := a.snapshot(w, r)
	if !ok {
		return
	}
	if export {
		pins := map[string]string{
			"expectedDatasetId": snapshot.DatasetID, "expectedVersion": snapshot.Version,
			"expectedHistoryRevision": history.Revision, "expectedAsOf": now.Format(forecast.DateLayout),
		}
		for key, value := range pins {
			if values.Get(key) == "" || values.Get(key) != value {
				problem(w, 409, "FORECAST_STALE", "Склад, история или дата расчёта изменились. Рассчитайте план заново.")
				return
			}
		}
	}
	plan, err := forecast.Calculate(snapshot, history, options, now)
	if err != nil {
		problem(w, 422, "VALIDATION_FAILED", err.Error())
		return
	}
	if export {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="purchase-plan-%s.json"`, options.From))
	}
	writeJSON(w, 200, plan, export)
}

func decodeOptions(values url.Values) (forecast.Options, error) {
	options := forecast.Options{WarehouseID: values.Get("warehouseId"), From: values.Get("from"), Months: 1, SafetyPercent: 15}
	if !forecast.ValidID(options.WarehouseID) {
		return forecast.Options{}, fmt.Errorf("Укажите склад")
	}
	for _, field := range []struct {
		key   string
		label string
		value *int
	}{{"months", "длительность периода", &options.Months}, {"safetyPercent", "страховой запас", &options.SafetyPercent}} {
		if raw := values.Get(field.key); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				return forecast.Options{}, fmt.Errorf("Проверьте %s", field.label)
			}
			*field.value = value
		}
	}
	if raw := values.Get("leadTimeDays"); raw != "" {
		days, err := strconv.Atoi(raw)
		if err != nil {
			return forecast.Options{}, fmt.Errorf("Укажите срок поставки в целых днях")
		}
		options.LeadTimeDays = &days
	}
	return options, nil
}

func validateReferences(snapshot forecast.Snapshot, rows []forecast.Record) error {
	warehouses := make(map[string]bool, len(snapshot.Warehouses))
	materials := make(map[string]bool, len(snapshot.Materials))
	for _, warehouse := range snapshot.Warehouses {
		warehouses[warehouse.ID] = true
	}
	for _, material := range snapshot.Materials {
		materials[material.SKU] = true
	}
	for i, row := range rows {
		if !warehouses[row.WarehouseID] || !materials[row.SKU] {
			return fmt.Errorf("Запись %d ссылается на неизвестную пару склад %q, материал %q", i+1, row.WarehouseID, row.SKU)
		}
	}
	return nil
}

func decodeHistory(raw []byte, now time.Time) (forecast.HistoryData, error) {
	var input struct {
		Source  string `json:"source"`
		Records []struct {
			WarehouseID string `json:"warehouseId"`
			SKU         string `json:"sku"`
			Month       string `json:"month"`
			Demand      *int64 `json:"demand"`
		} `json:"records"`
	}
	if !utf8.Valid(raw) {
		return forecast.HistoryData{}, fmt.Errorf("Файл должен быть в UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Records == nil {
		return forecast.HistoryData{}, fmt.Errorf("Проверьте JSON с полями source, records и целочисленным demand")
	}
	if (input.Source != "actual" && input.Source != "synthetic") || len(input.Records) > forecast.MaxRecords {
		return forecast.HistoryData{}, fmt.Errorf("Укажите источник actual или synthetic и не более %d записей", forecast.MaxRecords)
	}
	data := forecast.HistoryData{Source: input.Source, Records: make([]forecast.Record, 0, len(input.Records))}
	for i, row := range input.Records {
		_, err := forecast.ParseMonth(row.Month)
		if row.Demand == nil || err != nil || row.Month >= now.Format(forecast.MonthLayout) {
			return forecast.HistoryData{}, fmt.Errorf("Запись %d должна содержать целый спрос за завершённый месяц", i+1)
		}
		data.Records = append(data.Records, forecast.Record{WarehouseID: row.WarehouseID, SKU: row.SKU, Month: row.Month, Demand: *row.Demand})
	}
	return data, nil
}

func problem(w http.ResponseWriter, status int, code, message string) {
	id := w.Header().Get("X-Request-ID")
	log.Printf("request_id=%s error_code=%s status=%d", id, code, status)
	writeJSON(w, status, map[string]map[string]string{
		"error": {"code": code, "message": message, "requestId": id},
	}, false)
}

func writeJSON(w http.ResponseWriter, status int, value any, pretty bool) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	_ = encoder.Encode(value)
}
