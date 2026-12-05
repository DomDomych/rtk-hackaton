package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayMetricsCountStatusWithoutDynamicPathLabels(t *testing.T) {
	gatewayMetrics = requestMetrics{}
	handler := gateway(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusConflict) }), "")
	req := httptest.NewRequest("POST", "/api/inventory/requests/R123/cancel", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusConflict {
		t.Fatal(response.Code)
	}
	metrics := httptest.NewRecorder()
	gatewayMetrics.serve(metrics, httptest.NewRequest("GET", "/metrics", nil))
	body := metrics.Body.String()
	if !strings.Contains(body, `xstack_gateway_requests_total{method="POST",service="inventory",status_class="4xx"} 1`) || strings.Contains(body, "R123") {
		t.Fatal(body)
	}
}
