package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func newTestApp(t *testing.T, logs io.Writer) *app {
	t.Helper()
	return newApp("test-host", "test-version", "unknown", newLogger(logs))
}

func TestEndpoints(t *testing.T) {
	handler := newTestApp(t, io.Discard).handler
	for _, tt := range []struct {
		method string
		path   string
		status int
		body   string
	}{
		{http.MethodGet, "/", http.StatusOK, "served by test-host\n"},
		{http.MethodGet, "/healthz", http.StatusOK, "OK"},
		{http.MethodGet, "/sickz", http.StatusInternalServerError, "Internal Server Error"},
		{http.MethodGet, "/version", http.StatusOK, "commit_hash"},
		{http.MethodGet, "/missing", http.StatusNotFound, "404 page not found"},
		{http.MethodPost, "/healthz", http.StatusMethodNotAllowed, "Method Not Allowed"},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tt.method, tt.path, nil))
			if response.Code != tt.status || !strings.Contains(response.Body.String(), tt.body) {
				t.Fatalf("got status %d and body %q, want %d and %q",
					response.Code, response.Body.String(), tt.status, tt.body)
			}
		})
	}
}

func TestVersionPayload(t *testing.T) {
	a := newTestApp(t, io.Discard)
	response := httptest.NewRecorder()
	a.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/version", nil))

	var payload struct {
		CommitHash string `json:"commit_hash"`
		BuildDate  int64  `json:"build_date"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode /version: %v", err)
	}
	if payload.CommitHash != "test-version" || payload.BuildDate != 0 {
		t.Errorf("unexpected /version payload: %+v", payload)
	}
}

func TestParseBuildDate(t *testing.T) {
	for buildDate, want := range map[string]int64{
		"unknown":    0,
		"":           0,
		"1700000000": 1700000000,
	} {
		if got := parseBuildDate(buildDate); got != want {
			t.Errorf("parseBuildDate(%q) = %d, want %d", buildDate, got, want)
		}
	}
}

func TestMetricsExposition(t *testing.T) {
	a := newTestApp(t, io.Discard)
	a.fakeLoad.Set(1.234)

	// One request per known handler, plus a 404, a 405 and non-standard
	// methods, which must not create one series each.
	for _, req := range []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/healthz"},
		{http.MethodGet, "/sickz"},
		{http.MethodGet, "/missing"},
		{http.MethodPost, "/healthz"},
		{"FOO", "/healthz"},
		{"BAR", "/healthz"},
	} {
		a.handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(req.method, req.path, nil))
	}

	// Warm-up scrape: the exposition of the metrics handler itself is
	// counted after being served, so it shows up in the next scrape.
	a.handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/metrics", nil))

	response := httptest.NewRecorder()
	a.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("/metrics status = %d", response.Code)
	}
	body := response.Body.String()
	expected := []string{
		`app_info{build_timestamp="unknown",version="test-version"} 1`,
		`http_requests_total{code="200",handler="Default",method="get"} 1`,
		`http_requests_total{code="200",handler="Healthz",method="get"} 1`,
		`http_requests_total{code="500",handler="Sickz",method="get"} 1`,
		`http_requests_total{code="404",handler="NotFound",method="get"} 1`,
		`http_requests_total{code="405",handler="NotFound",method="post"} 1`,
		`http_requests_total{code="405",handler="NotFound",method="other"} 2`,
		`http_requests_total{code="200",handler="Metrics",method="get"} 1`,
		`http_request_duration_seconds_count{handler="Default"} 1`,
		`http_request_duration_seconds_bucket{handler="Default",le="+Inf"}`,
		"fake_load 1.234",
		"go_goroutines ",
		"promhttp_metric_handler_requests_total{code=\"200\"}",
	}
	// process_* collectors read /proc, so they only report on Linux.
	if runtime.GOOS == "linux" {
		expected = append(expected, "process_cpu_seconds_total ")
	}
	for _, want := range expected {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}

func TestAccessLogs(t *testing.T) {
	var logs bytes.Buffer
	a := newTestApp(t, &logs)
	cases := []struct {
		method string
		path   string
		name   string
	}{
		{http.MethodGet, "/?foo=a%20b", "Default"},
		{http.MethodGet, "/version", "Version"},
		{http.MethodGet, "/sickz", "Sickz"},
		{http.MethodGet, "/metrics", "Metrics"},
		{http.MethodGet, "/missing", "NotFound"},
		{http.MethodPost, "/healthz", "NotFound"},
	}
	for _, tt := range cases {
		request := httptest.NewRequest(tt.method, tt.path, nil)
		request.RemoteAddr = "192.0.2.1:1234"
		a.handler.ServeHTTP(httptest.NewRecorder(), request)
	}

	decoder := json.NewDecoder(&logs)
	for _, tt := range cases {
		var entry struct {
			Marker     []string `json:"@marker"`
			AppName    string   `json:"appname"`
			Date       string   `json:"date"`
			DurationNS *int64   `json:"duration_ns"`
			Handler    string   `json:"handler"`
			Hostname   string   `json:"hostname"`
			Level      string   `json:"level"`
			Message    string   `json:"message"`
			Method     string   `json:"method"`
			RemoteAddr string   `json:"remote_addr"`
			RequestURL string   `json:"request_url"`
		}
		if err := decoder.Decode(&entry); err != nil {
			t.Fatalf("decode access log: %v", err)
		}
		if !reflect.DeepEqual(entry.Marker, []string{"sourcecode", "golang"}) ||
			entry.AppName != "/app" || entry.Handler != tt.name ||
			entry.Hostname != "test-host" || entry.Level != "info" ||
			entry.Message != "API call" || entry.Method != tt.method ||
			entry.RemoteAddr != "192.0.2.1:1234" || entry.RequestURL != tt.path ||
			entry.DurationNS == nil || *entry.DurationNS < 0 {
			t.Errorf("unexpected access log: %+v", entry)
		}
		if _, err := time.Parse(time.RFC3339, entry.Date); err != nil || !strings.HasSuffix(entry.Date, "Z") {
			t.Errorf("invalid UTC date %q", entry.Date)
		}
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Errorf("expected exactly %d access logs, got %v, %v", len(cases), extra, err)
	}
}

func TestHealthzDoesNotLog(t *testing.T) {
	var logs bytes.Buffer
	a := newTestApp(t, &logs)
	for _, path := range []string{"/healthz", "/healthz?probe=1"} {
		response := httptest.NewRecorder()
		a.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.String() != "OK" {
			t.Errorf("%s returned status %d and body %q", path, response.Code, response.Body.String())
		}
	}
	if logs.Len() != 0 {
		t.Errorf("health checks produced logs: %s", logs.String())
	}
}

func TestUpdateFakeLoadStaysInRange(t *testing.T) {
	a := newTestApp(t, io.Discard)
	a.fakeLoad.Set(-1) // out of range, so a missing update is detected

	// With a canceled context, updateFakeLoad sets a single value and returns.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.updateFakeLoad(ctx)

	load := testutil.ToFloat64(a.fakeLoad)
	if load < 0 || load > 3 {
		t.Errorf("fake_load out of range [0, 3]: %v", load)
	}
}
