package main

import (
	"crypto/rand"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", gatewayMetrics.serve)
	mux.Handle("/api/inventory/", upstream("INVENTORY_URL", "http://inventory-api:8080"))
	mux.Handle("/api/logistics/", upstream("LOGISTICS_URL", "http://logistics-api:8080"))
	mux.Handle("/api/assistant/", upstream("ASSISTANT_URL", "http://assistant-api:8080"))
	mux.Handle("/api/forecast/", upstream("FORECAST_URL", "http://forecast-api:8080"))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Адрес не найден")
	})

	server := &http.Server{
		Addr:              env("HTTP_ADDR", ":8080"),
		Handler:           gateway(mux, os.Getenv("CORS_ALLOWED_ORIGIN")),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       18 * time.Second,
		WriteTimeout:      22 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("api-gateway listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}

func upstream(variable, fallback string) http.Handler {
	target, err := url.Parse(env(variable, fallback))
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		log.Fatalf("invalid upstream %s", variable)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 12 * time.Second

	return &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.SetXForwarded()
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("X-Request-ID")
			return nil
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("service=api-gateway request_id=%s upstream_error_type=%T", r.Header.Get("X-Request-ID"), err)
			writeError(w, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE", "Сервис недоступен")
		},
	}
}

var validRequestID = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)
var gatewayMetrics requestMetrics

func gateway(next http.Handler, allowedOrigins string) http.Handler {
	allowed := make(map[string]bool)
	for _, origin := range strings.Split(allowedOrigins, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			allowed[origin] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if len(r.Header.Values("X-Request-ID")) != 1 || !validRequestID.MatchString(requestID) {
			requestID = rand.Text()
		}
		r.Header.Set("X-Request-ID", requestID)
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		if allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID")
			w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, Content-Disposition")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if origin != "" && !allowed[origin] && r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeError(w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "Источник запроса запрещён")
				return
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

		start := time.Now()
		writer := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(writer, r)
		if writer.status == 0 {
			writer.status = http.StatusOK
		}
		elapsed := time.Since(start)
		if r.URL.Path != "/metrics" {
			gatewayMetrics.observe(r.Method, serviceName(r.URL.Path), writer.status, elapsed)
		}
		log.Printf("service=api-gateway request_id=%s method=%s upstream=%s status=%d duration_ms=%d", requestID, r.Method, serviceName(r.URL.Path), writer.status, elapsed.Milliseconds())
	})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	log.Printf("request_id=%s error_code=%s status=%d", w.Header().Get("X-Request-ID"), code, status)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]map[string]string{
		"error": {"code": code, "message": message, "requestId": w.Header().Get("X-Request-ID")},
	})
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
