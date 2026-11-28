// Observability plumbing: structured JSON logs, request IDs, and Prometheus
// RED metrics (Rate, Errors, Duration). Kept in its own file so the handlers
// in main.go stay about business logic.
//
// Why each piece exists:
//   - JSON logs   → Loki can index fields (level, route, status, request_id),
//     and the AIOps incident analyzer can parse them reliably.
//   - request_id  → one ID ties together the access log line, any error log
//     lines, and the response header the client sees.
//   - /metrics    → Prometheus scrapes it; alerts and dashboards are built on
//     http_requests_total and http_request_duration_seconds.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

const requestIDHeader = "X-Request-ID"

var (
	httpRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "HTTP requests processed, by method, route and status code.",
	}, []string{"method", "route", "status"})

	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency, by method and route.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
	}, []string{"method", "route"})

	httpInFlight = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "HTTP requests currently being served.",
	})

	dbUp = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "devboard_db_up",
		Help: "1 if the last readiness check could reach Postgres, else 0.",
	})
)

// newLogger returns a JSON slog logger. LOG_LEVEL=debug enables debug lines.
func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})).
		With("service", "devboard-backend")
}

// requestID reuses an incoming X-Request-ID (e.g. set by Envoy) or makes one.
func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(requestIDHeader)
		if id == "" || len(id) > 64 {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		c.Set("request_id", id)
		c.Header(requestIDHeader, id)
		c.Next()
	}
}

// observe records metrics and writes one JSON access-log line per request.
// The route label uses the matched pattern (/tasks/:id, not /tasks/42) so the
// number of time series stays bounded no matter what URLs clients send.
func observe(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		httpInFlight.Inc()
		c.Next()
		httpInFlight.Dec()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		status := c.Writer.Status()
		elapsed := time.Since(start)

		httpRequests.WithLabelValues(c.Request.Method, route, strconv.Itoa(status)).Inc()
		httpDuration.WithLabelValues(c.Request.Method, route).Observe(elapsed.Seconds())

		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		case isProbe(route):
			level = slog.LevelDebug // keep kubelet/Prometheus polling out of the logs
		}
		logger.Log(c.Request.Context(), level, "request",
			"request_id", c.GetString("request_id"),
			"method", c.Request.Method,
			"route", route,
			"path", c.Request.URL.Path,
			"status", status,
			"duration_ms", float64(elapsed.Microseconds())/1000,
			"client_ip", c.ClientIP(),
		)
	}
}

func isProbe(route string) bool {
	return route == "/health" || route == "/ready" || route == "/metrics"
}
