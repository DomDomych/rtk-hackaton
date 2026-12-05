package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

var latencyBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30}

type metricValue struct {
	Count   int64
	Sum     float64
	Buckets []int64
}

type requestMetrics struct {
	mu     sync.Mutex
	values map[string]*metricValue
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func serviceName(path string) string {
	for _, name := range []string{"inventory", "logistics", "assistant", "forecast"} {
		if strings.HasPrefix(path, "/api/"+name+"/") {
			return name
		}
	}
	return "other"
}

func (m *requestMetrics) observe(method, service string, status int, elapsed time.Duration) {
	key := fmt.Sprintf("%s|%s|%dxx", method, service, status/100)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values == nil {
		m.values = make(map[string]*metricValue)
	}
	v := m.values[key]
	if v == nil {
		v = &metricValue{Buckets: make([]int64, len(latencyBuckets))}
		m.values[key] = v
	}
	v.Count++
	seconds := elapsed.Seconds()
	v.Sum += seconds
	for i, bound := range latencyBuckets {
		if seconds <= bound {
			v.Buckets[i]++
		}
	}
}

func (m *requestMetrics) serve(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.values))
	for key := range m.values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		parts := strings.Split(key, "|")
		v := m.values[key]
		labels := fmt.Sprintf("method=%q,service=%q,status_class=%q", parts[0], parts[1], parts[2])
		fmt.Fprintf(w, "xstack_gateway_requests_total{%s} %d\n", labels, v.Count)
		for i, bound := range latencyBuckets {
			fmt.Fprintf(w, "xstack_gateway_request_duration_seconds_bucket{%s,le=\"%g\"} %d\n", labels, bound, v.Buckets[i])
		}
		fmt.Fprintf(w, "xstack_gateway_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n", labels, v.Count)
		fmt.Fprintf(w, "xstack_gateway_request_duration_seconds_sum{%s} %g\n", labels, v.Sum)
		fmt.Fprintf(w, "xstack_gateway_request_duration_seconds_count{%s} %d\n", labels, v.Count)
	}
}
