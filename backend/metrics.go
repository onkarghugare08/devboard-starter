package main

// Prometheus metrics, served on the internal port (METRICS_PORT, default 9090)
// together with the Alertmanager webhook (alerts.go). The port is separate so
// the public nginx /api/* proxy can never expose it. Only the monitoring
// namespace is allowed to reach it (NetworkPolicy in devboard-chart).

import (
	"database/sql"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	metricsRegistry = prometheus.NewRegistry()

	// Error ratio: sum(rate(devboard_http_requests_total{status=~"5.."}[5m])) / sum(rate(devboard_http_requests_total[5m]))
	// Alert: DevBoardHighErrorRate (> 5% for 5m).
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "devboard_http_requests_total",
		Help: "HTTP requests handled by the backend, by route template and status code.",
	}, []string{"method", "route", "status"})

	// p95: histogram_quantile(0.95, sum by (le, route) (rate(devboard_http_request_duration_seconds_bucket[5m])))
	// Alert: DevBoardHighLatency (p95 > 1s for 10m).
	httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "devboard_http_request_duration_seconds",
		Help:    "HTTP request latency by route template. /chat is excluded (streams; see devboard_chat_duration_seconds).",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
	}, []string{"method", "route"})

	// Failure ratio: sum(rate(devboard_chat_requests_total{outcome!~"ok|invalid|client_cancel"}[15m])) / sum(rate(devboard_chat_requests_total[15m]))
	// Alert: DevBoardAssistantFailing (> 50% for 10m).
	chatRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "devboard_chat_requests_total",
		Help: "AI assistant requests by outcome (ok, invalid, busy, db_error, warming_up, unavailable, upstream_error, stream_timeout, client_cancel, stream_error).",
	}, []string{"outcome"})

	// p90 answer time: histogram_quantile(0.9, sum by (le) (rate(devboard_chat_duration_seconds_bucket[15m])))
	chatDuration = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "devboard_chat_duration_seconds",
		Help:    "Time from calling Ollama to the end of the streamed answer.",
		Buckets: []float64{.5, 1, 2, 5, 10, 20, 30, 60, 90, 120},
	})

	// Output tokens/s: rate(devboard_chat_tokens_total{type="output"}[5m])
	chatTokens = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "devboard_chat_tokens_total",
		Help: "Tokens processed by the model, by type (prompt, output).",
	}, []string{"type"})

	// Saturation: max(devboard_chat_inflight) vs CHAT_MAX_CONCURRENCY (busy => 429s).
	chatInflight = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "devboard_chat_inflight",
		Help: "AI assistant requests currently being answered.",
	})
)

func init() {
	metricsRegistry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		httpRequests, httpDuration,
		chatRequests, chatDuration, chatTokens, chatInflight,
	)
}

// registerDBMetrics exports the sql.DB pool stats (open/in-use/idle, waits).
func registerDBMetrics(db *sql.DB) {
	metricsRegistry.MustRegister(collectors.NewDBStatsCollector(db, "devboard"))
}

// metricsMiddleware counts every request and writes one JSON access-log line
// (replacing gin's text logger, so Loki can parse it). It labels by route
// template (/tasks/:id), never the raw path, to keep cardinality bounded.
func metricsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		method := c.Request.Method
		httpRequests.WithLabelValues(method, route, strconv.Itoa(c.Writer.Status())).Inc()
		elapsed := time.Since(start)
		if route != "/chat" {
			httpDuration.WithLabelValues(method, route).Observe(elapsed.Seconds())
		}
		// Health probes every few seconds would drown the logs.
		if route != "/health" {
			slog.Info("request", "method", method, "route", route,
				"status", c.Writer.Status(), "duration_ms", elapsed.Milliseconds())
		}
	}
}

func metricsHandler() http.Handler {
	return promhttp.HandlerFor(metricsRegistry, promhttp.HandlerOpts{Registry: metricsRegistry})
}

// serveInternal runs the internal listener: /metrics, plus the Alertmanager
// webhook and the explanation history. A failure here is logged, not fatal:
// the app keeps serving users without them.
func serveInternal(port string, alerts *alertExplainer) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", metricsHandler())
	mux.HandleFunc("/alerts/webhook", alerts.webhookHandler)
	mux.HandleFunc("/alerts", alerts.historyHandler)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	slog.Info("internal listener", "addr", srv.Addr, "paths", "/metrics /alerts/webhook /alerts")
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("internal server stopped", "error", err)
	}
}
