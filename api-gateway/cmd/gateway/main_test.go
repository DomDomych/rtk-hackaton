package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGatewayRequestID(t *testing.T) {
	handler := gateway(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Request-ID") == "" || r.Header.Get("X-Request-ID") != w.Header().Get("X-Request-ID") {
			t.Fatal("request and response IDs differ")
		}
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Адрес не найден")
	}), "")
	for _, id := range []string{"audit-preserved-id", "", "invalid id"} {
		request := httptest.NewRequest(http.MethodGet, "/api/unknown", nil)
		request.Header.Set("X-Request-ID", id)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		got := response.Header().Get("X-Request-ID")
		if !validRequestID.MatchString(got) || (validRequestID.MatchString(id) && got != id) {
			t.Fatalf("incoming ID %q, got %q", id, got)
		}
	}
}

func TestGatewayOriginForWrites(t *testing.T) {
	handler := gateway(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}), "http://localhost:3000,http://127.0.0.1:3000")
	for _, entry := range []struct {
		method, origin string
		status         int
	}{
		{http.MethodPost, "https://example.invalid", http.StatusForbidden},
		{http.MethodOptions, "https://example.invalid", http.StatusForbidden},
		{http.MethodPost, "http://localhost:3000", http.StatusAccepted},
		{http.MethodOptions, "http://127.0.0.1:3000", http.StatusNoContent},
		{http.MethodPost, "", http.StatusAccepted},
	} {
		request := httptest.NewRequest(entry.method, "/api/inventory/import", nil)
		if entry.origin != "" {
			request.Header.Set("Origin", entry.origin)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != entry.status {
			t.Fatalf("%s %q: received %d, want %d", entry.method, entry.origin, response.Code, entry.status)
		}
		if entry.status == http.StatusNoContent && response.Header().Get("Access-Control-Allow-Origin") != entry.origin {
			t.Fatal("preflight response did not include allowed origin")
		}
	}
}
