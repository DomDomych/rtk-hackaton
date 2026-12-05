package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"rtk-hackaton/logistics/internal/jobs"
)

type Backend interface {
	Submit(context.Context, string, string, string, string) (jobs.State, error)
	Dispatch(context.Context, string, string, string) (jobs.DispatchResult, error)
}

type JobReader interface {
	Job(context.Context, string) (jobs.State, error)
}

type handler struct {
	service Backend
	store   JobReader
}

func NewHandler(service Backend, store JobReader, probe func(context.Context) error) http.Handler {
	h := handler{service, store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	readiness := ready(probe)
	mux.HandleFunc("GET /readyz", readiness)
	mux.HandleFunc("GET /api/logistics/healthz", readiness)
	mux.HandleFunc("GET /api/logistics/readyz", readiness)
	mux.HandleFunc("POST /api/logistics/jobs", h.submit)
	mux.HandleFunc("GET /api/logistics/jobs/{jobId}", h.job)
	mux.HandleFunc("POST /api/logistics/plans/{planId}/dispatch", h.dispatch)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		_, pattern := mux.Handler(r)
		writer := &loggedResponse{ResponseWriter: w}
		defer func() {
			status := writer.status
			if status == 0 {
				status = http.StatusOK
			}
			route := pattern
			if route == "" {
				route = "unmatched"
			}
			log.Printf("service=logistics-api request_id=%s method=%s route=%q status=%d duration_ms=%d", r.Header.Get("X-Request-ID"), r.Method, route, status, time.Since(started).Milliseconds())
		}()
		if pattern != "" {
			mux.ServeHTTP(writer, r)
			return
		}
		allowed := make([]string, 0, 3)
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost} {
			probe := *r
			probe.Method = method
			if _, match := mux.Handler(&probe); match != "" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) != 0 {
			writer.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(writer, r, jobs.Problem{Status: http.StatusMethodNotAllowed, Failure: jobs.Failure{Code: "METHOD_NOT_ALLOWED", Message: "Метод не поддерживается"}})
		} else {
			writeError(writer, r, jobs.Problem{Status: http.StatusNotFound, Failure: jobs.Failure{Code: "NOT_FOUND", Message: "Адрес не найден"}})
		}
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

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func ready(probe func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := probe(ctx); err != nil {
			writeError(w, r, jobs.ErrUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}

func (h handler) submit(w http.ResponseWriter, r *http.Request) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		writeError(w, r, jobs.Problem{Status: http.StatusUnsupportedMediaType, Failure: jobs.Failure{Code: "UNSUPPORTED_MEDIA_TYPE", Message: "Ожидается Content-Type: application/json"}})
		return
	}
	var input struct {
		DatasetID       string `json:"datasetId"`
		RequestID       string `json:"requestId"`
		ExpectedVersion string `json:"expectedVersion"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&input); err == nil {
		err = decoder.Decode(new(any))
		if err == io.EOF {
			err = nil
		} else if err == nil {
			err = jobs.ErrInvalid
		}
	}
	if err != nil {
		bodyError(w, r, err)
		return
	}
	state, err := h.service.Submit(r.Context(), input.DatasetID, input.RequestID, input.ExpectedVersion, r.Header.Get("X-Request-ID"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/logistics/jobs/"+state.ID)
	writeJSON(w, http.StatusAccepted, struct {
		ID     string `json:"jobId"`
		Status string `json:"status"`
	}{state.ID, state.Status})
}

func (h handler) job(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("jobId")
	if !jobs.ValidID(id) {
		writeError(w, r, jobs.ErrInvalid)
		return
	}
	state, err := h.store.Job(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (h handler) dispatch(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, 4096)
	raw, err := io.ReadAll(body)
	if err != nil {
		bodyError(w, r, err)
		return
	}
	if len(raw) != 0 {
		writeError(w, r, jobs.ErrInvalid)
		return
	}
	result, err := h.service.Dispatch(r.Context(), r.PathValue("planId"), r.URL.Query().Get("requestId"), r.Header.Get("X-Request-ID"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func bodyError(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, jobs.Problem{Status: http.StatusRequestEntityTooLarge, Failure: jobs.Failure{Code: "BODY_TOO_LARGE", Message: "Тело запроса слишком большое"}})
		return
	}
	writeError(w, r, jobs.ErrInvalid)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	problem := jobs.ErrUnavailable
	if !errors.As(err, &problem) {
		problem = jobs.ErrUnavailable
	}
	log.Printf("request_id=%s error_code=%s error=%v", r.Header.Get("X-Request-ID"), problem.Code, err)
	writeJSON(w, problem.Status, map[string]any{
		"error": struct {
			jobs.Failure
			RequestID string `json:"requestId"`
		}{problem.Failure, r.Header.Get("X-Request-ID")},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
