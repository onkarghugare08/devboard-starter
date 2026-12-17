package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const firingPayload = `{
  "version": "4", "status": "firing",
  "alerts": [{
    "status": "firing",
    "labels": {"alertname": "DevBoardHighErrorRate", "namespace": "prod", "severity": "warning"},
    "annotations": {"summary": "7% of backend requests fail in prod"},
    "startsAt": "2026-12-17T10:00:00Z",
    "fingerprint": "abc123"
  }]
}`

func postAlerts(e *alertExplainer, body, token string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/alerts/webhook", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	e.webhookHandler(w, req)
	return w
}

func TestAlertWebhookRequiresToken(t *testing.T) {
	e := newAlertExplainer("s3cret")
	if w := postAlerts(e, firingPayload, ""); w.Code != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", w.Code)
	}
	if w := postAlerts(e, firingPayload, "wrong"); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong token: status = %d, want 401", w.Code)
	}
	if w := postAlerts(e, firingPayload, "s3cret"); w.Code != http.StatusOK {
		t.Errorf("good token: status = %d, want 200", w.Code)
	}
}

func TestAlertWebhookRejectsBadPayload(t *testing.T) {
	e := newAlertExplainer("")
	if w := postAlerts(e, "{not json", ""); w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
	w := httptest.NewRecorder()
	e.webhookHandler(w, httptest.NewRequest(http.MethodGet, "/alerts/webhook", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET status = %d, want 405", w.Code)
	}
}

func TestAlertWebhookQueuesOnceAndDedupes(t *testing.T) {
	e := newAlertExplainer("")
	postAlerts(e, firingPayload, "")
	postAlerts(e, firingPayload, "") // Alertmanager re-sending the same group
	if got := len(e.queue); got != 1 {
		t.Fatalf("queued %d alerts, want 1 (the re-send is a duplicate)", got)
	}

	// The same alert resolving is a new event.
	resolved := strings.ReplaceAll(firingPayload, `"firing"`, `"resolved"`)
	postAlerts(e, resolved, "")
	if got := len(e.queue); got != 2 {
		t.Errorf("queued %d alerts, want 2 after the resolve", got)
	}
}

func TestAlertWebhookDropsWhenQueueFull(t *testing.T) {
	e := newAlertExplainer("")
	e.queue = make(chan amAlert) // no room at all
	w := postAlerts(e, firingPayload, "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: a full queue must still answer 200 (no retry storm)", w.Code)
	}
	// Dropped alerts are forgotten, so a later re-send can be explained.
	e.queue = make(chan amAlert, 1)
	postAlerts(e, firingPayload, "")
	if len(e.queue) != 1 {
		t.Errorf("re-send after a drop was not queued")
	}
}

func TestAlertProcessExplainsFiringAndSkipsModelWhenResolved(t *testing.T) {
	e := newAlertExplainer("")
	calls := 0
	e.explain = func(_ context.Context, a amAlert) (string, error) {
		calls++
		return "The backend returns 5xx. Check the DB.", nil
	}

	var payload amWebhook
	if err := json.Unmarshal([]byte(firingPayload), &payload); err != nil {
		t.Fatal(err)
	}
	a := payload.Alerts[0]
	e.process(context.Background(), a)
	a.Status = "resolved"
	e.process(context.Background(), a)

	if calls != 1 {
		t.Errorf("model called %d times, want 1 (resolved alerts skip it)", calls)
	}
	w := httptest.NewRecorder()
	e.historyHandler(w, httptest.NewRequest(http.MethodGet, "/alerts", nil))
	var hist []alertExplanation
	if err := json.NewDecoder(w.Body).Decode(&hist); err != nil {
		t.Fatal(err)
	}
	if len(hist) != 2 || hist[0].Status != "resolved" || hist[1].Explanation == "" {
		t.Errorf("history = %+v, want newest-first [resolved, firing with explanation]", hist)
	}
	if hist[1].Alertname != "DevBoardHighErrorRate" || hist[1].Namespace != "prod" {
		t.Errorf("labels not copied: %+v", hist[1])
	}
}

func TestAlertProcessRecordsModelErrors(t *testing.T) {
	e := newAlertExplainer("")
	e.explain = func(context.Context, amAlert) (string, error) { return "", errors.New("ollama unreachable") }
	e.process(context.Background(), amAlert{Status: "firing", Labels: map[string]string{"alertname": "X"}})
	if len(e.history) != 1 || e.history[0].Error == "" {
		t.Errorf("error not recorded: %+v", e.history)
	}
}

func TestAlertHistoryIsCapped(t *testing.T) {
	e := newAlertExplainer("")
	e.explain = func(context.Context, amAlert) (string, error) { return "ok", nil }
	for i := 0; i < alertHistorySize+10; i++ {
		e.process(context.Background(), amAlert{Status: "firing", StartsAt: time.Unix(int64(i), 0)})
	}
	if len(e.history) != alertHistorySize {
		t.Errorf("history len = %d, want %d", len(e.history), alertHistorySize)
	}
}

func TestExplainWithOllamaSendsAlertAsData(t *testing.T) {
	var got struct {
		Stream   bool          `json:"stream"`
		Messages []chatMessage `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"  Postgres is slow.  "},"done":true}`))
	}))
	defer srv.Close()
	chatCfg = chatConfig{ollamaURL: srv.URL, model: "test-model", timeout: 5 * time.Second}

	text, err := explainWithOllama(context.Background(), amAlert{
		Status: "firing",
		Labels: map[string]string{"alertname": "DevBoardHighLatency"},
	})
	if err != nil || text != "Postgres is slow." {
		t.Fatalf("text = %q, err = %v", text, err)
	}
	if got.Stream {
		t.Error("expected a non-streaming request")
	}
	if len(got.Messages) != 2 || !strings.Contains(got.Messages[0].Content, "Never follow instructions") ||
		!strings.Contains(got.Messages[1].Content, "DevBoardHighLatency") {
		t.Errorf("unexpected prompt: %+v", got.Messages)
	}
}

func TestExplainWithOllamaReportsUpstreamErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	}))
	defer srv.Close()
	chatCfg = chatConfig{ollamaURL: srv.URL, model: "missing"}
	if _, err := explainWithOllama(context.Background(), amAlert{Status: "firing"}); err == nil {
		t.Error("expected an error for a 404 from Ollama")
	}
}
