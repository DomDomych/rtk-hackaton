package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthReportsDependencyFailure(t *testing.T) {
	handler := NewHandler(nil, nil, func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("readiness probe lacks deadline")
		}
		return errors.New("dependency unavailable")
	})
	for path, want := range map[string]int{
		"/healthz":               http.StatusOK,
		"/readyz":                http.StatusServiceUnavailable,
		"/api/logistics/healthz": http.StatusServiceUnavailable,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want {
			t.Fatalf("%s: received %d, want %d", path, response.Code, want)
		}
	}
}
