package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestMetricsMiddlewareLabelsByRouteTemplate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(metricsMiddleware())
	r.GET("/tasks/:id", func(c *gin.Context) { c.Status(http.StatusTeapot) })

	before := testutil.ToFloat64(httpRequests.WithLabelValues("GET", "/tasks/:id", "418"))
	for _, id := range []string{"1", "2", "3"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/tasks/"+id, nil))
	}
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nope", nil))

	if got := testutil.ToFloat64(httpRequests.WithLabelValues("GET", "/tasks/:id", "418")) - before; got != 3 {
		t.Errorf("requests for /tasks/:id = %v, want 3 (one series, not one per id)", got)
	}
	if got := testutil.ToFloat64(httpRequests.WithLabelValues("GET", "unmatched", "404")); got < 1 {
		t.Errorf("unmatched route not counted")
	}
}

func TestChatOutcomesAreCounted(t *testing.T) {
	ok := func() float64 { return testutil.ToFloat64(chatRequests.WithLabelValues("ok")) }
	down := func() float64 { return testutil.ToFloat64(chatRequests.WithLabelValues("unavailable")) }
	output := func() float64 { return testutil.ToFloat64(chatTokens.WithLabelValues("output")) }

	r, _ := setupChat(t, streamingOllama("hi"))
	okBefore, outBefore := ok(), output()
	if w := postChat(r, `{"message":"hi"}`); w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if ok()-okBefore != 1 {
		t.Errorf("ok outcome not counted")
	}
	if output()-outBefore != 3 { // streamingOllama reports eval_count 3
		t.Errorf("output tokens = %v, want 3", output()-outBefore)
	}

	downBefore := down()
	chatCfg.ollamaURL = "http://127.0.0.1:1"
	postChat(r, `{"message":"hi"}`)
	if down()-downBefore != 1 {
		t.Errorf("unavailable outcome not counted")
	}
	if v := testutil.ToFloat64(chatInflight); v != 0 {
		t.Errorf("inflight = %v after requests finished, want 0", v)
	}
}

func TestMetricsEndpointExposesDevboardMetrics(t *testing.T) {
	w := httptest.NewRecorder()
	metricsHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := w.Body.String()
	for _, name := range []string{"devboard_http_requests_total", "devboard_chat_requests_total", "go_goroutines"} {
		if !strings.Contains(body, name) {
			t.Errorf("/metrics is missing %s", name)
		}
	}
}
