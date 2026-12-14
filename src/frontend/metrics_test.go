package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/sirupsen/logrus"
)

func TestFrontendMetrics(t *testing.T) {
	counter := httpRequestsTotal.WithLabelValues("201")
	before := testutil.ToFloat64(counter)

	handler := &logHandler{
		log: logrus.New(),
		next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
		}),
	}

	handler.ServeHTTP(
		httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/", nil),
	)

	if testutil.ToFloat64(counter) != before+1 {
		t.Fatal("HTTP request counter was not incremented")
	}

	response := httptest.NewRecorder()

	promhttp.HandlerFor(metricsRegistry, promhttp.HandlerOpts{}).
		ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("Unexpected metrics response status: %d", response.Code)
	}

	for _, metric := range []string{
		"frontend_http_requests_total",
		"frontend_http_request_duration_seconds_count",
	} {
		if !strings.Contains(response.Body.String(), metric) {
			t.Errorf("Missing metric: %s", metric)
		}
	}
}
