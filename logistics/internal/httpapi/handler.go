package httpapi

import (
	"encoding/json"
	"net/http"
)

func NewHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /api/logistics/healthz", health)
	mux.HandleFunc("POST /api/logistics/jobs", notImplemented)
	mux.HandleFunc("GET /api/logistics/jobs/{jobId}", notImplemented)
	mux.HandleFunc("POST /api/logistics/plans/{planId}/dispatch", notImplemented)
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
