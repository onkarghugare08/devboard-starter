// HTTP-layer tests that run in CI without a database.
package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func TestEnvReturnsFallbackWhenUnset(t *testing.T) {
	os.Unsetenv("DEVBOARD_TEST_KEY")
	if got := env("DEVBOARD_TEST_KEY", "fallback"); got != "fallback" {
		t.Errorf("env() = %q, want %q", got, "fallback")
	}
}

func TestEnvReturnsValueWhenSet(t *testing.T) {
	t.Setenv("DEVBOARD_TEST_KEY", "real")
	if got := env("DEVBOARD_TEST_KEY", "fallback"); got != "real" {
		t.Errorf("env() = %q, want %q", got, "real")
	}
}

func do(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	newRouter().ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestHealthIsOKWithoutDB(t *testing.T) {
	w := do(t, http.MethodGet, "/health")
	if w.Code != http.StatusOK {
		t.Fatalf("/health = %d, want 200", w.Code)
	}
	if w.Header().Get(requestIDHeader) == "" {
		t.Error("response is missing X-Request-ID header")
	}
}

func TestReadyFailsWithoutDB(t *testing.T) {
	db = nil
	if w := do(t, http.MethodGet, "/ready"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("/ready = %d, want 503 when no DB", w.Code)
	}
}

func TestMetricsExposesREDMetricsWithRoutePattern(t *testing.T) {
	do(t, http.MethodPatch, "/tasks/abc") // 400 (invalid id), never reaches the DB
	body := do(t, http.MethodGet, "/metrics").Body.String()

	for _, want := range []string{
		`http_requests_total{method="PATCH",route="/tasks/:id",status="400"}`,
		`http_request_duration_seconds_bucket`,
		`devboard_db_up`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing %s", want)
		}
	}
	// Raw IDs must never become labels (unbounded cardinality).
	if strings.Contains(body, `route="/tasks/abc"`) {
		t.Error("route label leaked the raw path")
	}
}

func TestBuildDSNEscapesRDSStylePassword(t *testing.T) {
	t.Setenv("POSTGRES_URL", "")
	t.Setenv("POSTGRES_USER", "app")
	t.Setenv("POSTGRES_PASSWORD", "p@ss/w:rd?#")
	t.Setenv("POSTGRES_HOST", "db.example.internal")
	t.Setenv("POSTGRES_DB", "devboard")
	t.Setenv("POSTGRES_SSLMODE", "require")

	u, err := url.Parse(buildDSN())
	if err != nil {
		t.Fatalf("DSN does not parse: %v", err)
	}
	if pw, _ := u.User.Password(); pw != "p@ss/w:rd?#" {
		t.Errorf("password round-trip = %q", pw)
	}
	if u.Host != "db.example.internal:5432" || u.Query().Get("sslmode") != "require" {
		t.Errorf("unexpected DSN: %s", u.Redacted())
	}
}

func TestBuildDSNPrefersPostgresURL(t *testing.T) {
	t.Setenv("POSTGRES_URL", "postgres://x:y@h:1/d")
	if got := buildDSN(); got != "postgres://x:y@h:1/d" {
		t.Errorf("buildDSN() = %q", got)
	}
}
