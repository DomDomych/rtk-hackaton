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
	"strings"
	"time"
)

func main() {
	mux := http.NewServeMux()
	mux.Handle("/api/inventory/", upstream("INVENTORY_URL", "http://inventory-api:8080"))
	mux.Handle("/api/logistics/", upstream("LOGISTICS_URL", "http://logistics-api:8080"))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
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
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("request_id=%s upstream_error=%v", r.Header.Get("X-Request-ID"), err)
			writeError(w, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE", "Сервис недоступен")
		},
	}
}

func gateway(next http.Handler, allowedOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := rand.Text()
		r.Header.Set("X-Request-ID", requestID)
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Add("Vary", "Origin")

		origin := r.Header.Get("Origin")
		if origin != "" && origin == allowedOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID")
			w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, Content-Disposition")
		}
		if r.Method == http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/") {
			if origin != "" && origin != allowedOrigin {
				writeError(w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "Источник запроса запрещён")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("request_id=%s method=%s path=%q elapsed=%s", requestID, r.Method, r.URL.Path, time.Since(start))
	})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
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
