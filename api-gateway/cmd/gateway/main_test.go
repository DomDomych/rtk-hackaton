package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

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
