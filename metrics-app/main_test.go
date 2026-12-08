package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestEndpointsAndMetrics(t *testing.T) {
	handler := newHandler("test-host", newAccessLogger(io.Discard))
	for _, tt := range []struct {
		path   string
		status int
		body   string
	}{
		{"/", http.StatusOK, "served by test-host"},
		{"/healthz", http.StatusOK, ""},
		{"/missing", http.StatusNotFound, "404 page not found"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if response.Code != tt.status || !strings.Contains(response.Body.String(), tt.body) {
				t.Fatalf("got status %d and body %q", response.Code, response.Body.String())
			}
		})
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", response.Code)
	}
	body := response.Body.String()
	for _, expected := range []string{
		`app_info{version="` + version + `"} 1`,
		`http_requests_total{code="200",method="get"} 2`,
		`http_requests_total{code="404",method="get"} 1`,
		`http_request_duration_seconds_count{method="get"} 3`,
		"go_goroutines ",
		"process_cpu_seconds_total ",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("metrics missing %q", expected)
		}
	}
	match := regexp.MustCompile(`(?m)^fake_load (\S+)$`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("fake_load missing from metrics")
	}
	load, err := strconv.ParseFloat(match[1], 64)
	if err != nil || load < 0 || load >= 100 {
		t.Fatalf("invalid fake_load %q", match[1])
	}
}

func TestAccessLogs(t *testing.T) {
	var logs bytes.Buffer
	handler := newHandler("test-host", newAccessLogger(&logs))
	cases := []struct {
		path        string
		handlerName string
	}{
		{"/?foo=a%20b", "Default"},
		{"/metrics", "Metrics"},
		{"/missing", "NotFound"},
	}
	for _, tt := range cases {
		request := httptest.NewRequest(http.MethodGet, tt.path, nil)
		request.RemoteAddr = "192.0.2.1:1234"
		handler.ServeHTTP(httptest.NewRecorder(), request)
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
			entry.AppName != "/app" || entry.Handler != tt.handlerName ||
			entry.Hostname != "test-host" || entry.Level != "info" ||
			entry.Message != "API call" || entry.Method != "GET" ||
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
		t.Errorf("expected exactly three access logs, got %v, %v", extra, err)
	}
}

func TestHealthzDoesNotLog(t *testing.T) {
	var logs bytes.Buffer
	handler := newHandler("test-host", newAccessLogger(&logs))
	for _, path := range []string{"/healthz", "/healthz?probe=1"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK {
			t.Errorf("%s returned status %d", path, response.Code)
		}
	}
	if logs.Len() != 0 {
		t.Errorf("health checks produced logs: %s", logs.String())
	}
}
