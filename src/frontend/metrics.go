package main

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
)

var (
	metricsRegistry = prometheus.NewRegistry()

	httpRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "frontend_http_requests_total",
			Help: "Total number of completed frontend HTTP requests.",
		},
		[]string{"status"},
	)

	httpRequestDuration = prometheus.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "frontend_http_request_duration_seconds",
			Help:    "Duration of frontend HTTP requests in seconds.",
			Buckets: prometheus.DefBuckets,
		},
	)
)

func init() {
	metricsRegistry.MustRegister(
		httpRequestsTotal,
		httpRequestDuration,
	)
}

func recordHTTPMetrics(r *http.Request, status int, duration time.Duration) {
	if strings.HasSuffix(r.URL.Path, "/_healthz") {
		return
	}

	if status == 0 {
		status = http.StatusOK
	}

	httpRequestsTotal.WithLabelValues(strconv.Itoa(status)).Inc()
	httpRequestDuration.Observe(duration.Seconds())
}

func startMetricsServer(log *logrus.Logger) error {
	mux := http.NewServeMux()

	mux.Handle("/metrics", promhttp.HandlerFor(
		metricsRegistry,
		promhttp.HandlerOpts{},
	))

	server := &http.Server{
		Addr:              ":9090",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}

	go func() {
		log.Info("Starting metrics server on port 9090")

		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.WithError(err).Error("Metrics server stopped")
		}
	}()

	return nil
}
