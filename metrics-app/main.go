// Command metrics-app is a self-contained application that demonstrates
// application monitoring: Prometheus metrics and structured access logs.
// It replaces the arnaudmz/metrics-app image used in OCTO training sessions:
// it replicates its observable contract (routes, metric names and label sets)
// without being a reconstruction of its sources. The /trollolo routes and
// their Redis dependency have been dropped: they are no longer used.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Injected at build time with -ldflags "-X main.version=... -X main.buildDate=...".
var (
	version   = "dev"
	buildDate = "unknown"
)

const addr = ":8080"

// route declares one HTTP endpoint. The route table is the single source of
// truth: it drives the serve mux, the "handler" label of the metrics, the
// "handler" field of the access logs and the access-log exemption of health
// checks, so adding a route is a one-line change.
type route struct {
	name    string // handler name, used as metrics label and log field
	pattern string // net/http routing pattern (method + path)
	path    string // request path matching the pattern
	handler http.HandlerFunc
	quiet   bool // true to omit the access log entry (health checks)
}

// app wires the HTTP handlers, the Prometheus registry and the middlewares.
type app struct {
	hostname     string
	version      string
	buildDate    string
	handler      http.Handler // complete middleware chain, ready to serve
	promHandler  http.Handler // Prometheus exposition
	fakeLoad     prometheus.Gauge
	requests     *prometheus.CounterVec
	duration     *prometheus.HistogramVec
	names        map[string]string // request path -> handler name
	quiet        map[string]bool   // request path -> skip access log
	accessLogger *slog.Logger
}

// routes returns the HTTP contract of the application: the one of the
// reference binary, minus the /trollolo routes backed by Redis.
func (a *app) routes() []route {
	return []route{
		{name: "Default", pattern: "GET /{$}", path: "/", handler: a.defaultHandler},
		{name: "Healthz", pattern: "GET /healthz", path: "/healthz", handler: a.healthzHandler, quiet: true},
		{name: "Sickz", pattern: "GET /sickz", path: "/sickz", handler: a.sickzHandler},
		{name: "Version", pattern: "GET /version", path: "/version", handler: a.versionHandler},
		{name: "Metrics", pattern: "GET /metrics", path: "/metrics", handler: a.promHandler.ServeHTTP},
	}
}

// newApp builds the application: handlers, middlewares and a dedicated
// Prometheus registry. Everything is injected, which keeps the handlers
// testable without global state.
func newApp(hostname, version, buildDate string, accessLogger *slog.Logger) *app {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	a := &app{
		hostname:     hostname,
		version:      version,
		buildDate:    buildDate,
		accessLogger: accessLogger,
		names:        make(map[string]string),
		quiet:        make(map[string]bool),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests made.",
		}, []string{"code", "handler", "method"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "The HTTP request latencies in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"handler"}),
		fakeLoad: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "fake_load",
			Help: "Fake load Gauge",
		}),
	}
	registry.MustRegister(a.requests, a.duration, a.fakeLoad)

	appInfo := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "app_info",
		Help: "Information about application",
	}, []string{"version", "build_timestamp"})
	appInfo.WithLabelValues(version, buildDate).Set(1)
	registry.MustRegister(appInfo)

	// The metrics handler self-instruments (promhttp_* series), like the
	// default handler used by the reference application.
	a.promHandler = promhttp.InstrumentMetricHandler(registry, promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))

	mux := http.NewServeMux()
	for _, rt := range a.routes() {
		mux.HandleFunc(rt.pattern, rt.handler)
		a.names[rt.path] = rt.name
		a.quiet[rt.path] = rt.quiet
	}

	a.handler = a.withAccessLog(a.withMetrics(mux))
	return a
}

// handlerName returns the name of the handler serving path, "NotFound"
// when no route matches (404 and 405 answered by the mux).
func (a *app) handlerName(path string) string {
	if name, ok := a.names[path]; ok {
		return name
	}
	return "NotFound"
}

func (a *app) defaultHandler(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "Request from %s served by %s\n", r.RemoteAddr, a.hostname)
}

func (a *app) healthzHandler(w http.ResponseWriter, _ *http.Request) {
	fmt.Fprint(w, "OK")
}

// sickzHandler always fails: it lets trainees observe an unhealthy
// application and validate their alerting.
func (a *app) sickzHandler(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

func (a *app) versionHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"commit_hash": a.version,
		"build_date":  parseBuildDate(a.buildDate),
	})
}

// parseBuildDate converts buildDate to a Unix timestamp. It accepts either
// an epoch (legacy builds) or an RFC 3339 date (the format passed by the
// repository build pipeline) and falls back to 0.
func parseBuildDate(buildDate string) int64 {
	if ts, err := strconv.ParseInt(buildDate, 10, 64); err == nil {
		return ts
	}
	if t, err := time.Parse(time.RFC3339, buildDate); err == nil {
		return t.Unix()
	}
	return 0
}

// statusWriter stores the status code produced by the wrapped handler so
// the metrics middleware can report it.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// withMetrics instruments every request - including the 404 and 405
// answered by the mux - with the request counter and the duration
// histogram, labeled by status code, handler and HTTP method.
func (a *app) withMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		name := a.handlerName(r.URL.Path)
		a.duration.WithLabelValues(name).Observe(time.Since(start).Seconds())
		a.requests.WithLabelValues(strconv.Itoa(sw.status), name, strings.ToLower(r.Method)).Inc()
	})
}

// newAccessLogger builds the JSON logger for request lines. Keys are
// aligned with the format produced by the reference application.
func newAccessLogger(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			switch attr.Key {
			case slog.TimeKey:
				return slog.String("date", attr.Value.Time().UTC().Format(time.RFC3339))
			case slog.LevelKey:
				return slog.String("level", strings.ToLower(attr.Value.String()))
			case slog.MessageKey:
				attr.Key = "message"
			}
			return attr
		},
	}))
}

// withAccessLog emits one structured log line per request, with the same
// fields as the reference application. Health checks are silenced to keep
// the log stream readable.
func (a *app) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.quiet[r.URL.Path] {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		defer func() {
			a.accessLogger.Info("API call",
				"@marker", []string{"sourcecode", "golang"},
				"appname", "/app",
				"duration_ns", time.Since(start).Nanoseconds(),
				"handler", a.handlerName(r.URL.Path),
				"hostname", a.hostname,
				"method", r.Method,
				"remote_addr", r.RemoteAddr,
				"request_url", r.URL.RequestURI(),
			)
		}()
		next.ServeHTTP(w, r)
	})
}

// updateFakeLoad simulates the application load: every 5 seconds it picks a
// new random value between 0 and 3, like the reference application. It
// stops as soon as ctx is canceled.
func (a *app) updateFakeLoad(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		a.fakeLoad.Set(rand.Float64() * 3)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func run() error {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}
	a := newApp(hostname, version, buildDate, newAccessLogger(os.Stdout))

	server := &http.Server{
		Addr:              addr,
		Handler:           a.handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go a.updateFakeLoad(ctx)

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.ListenAndServe()
	}()

	slog.Info("Starting metrics-app", "addr", addr, "version", version)
	select {
	case err := <-serverErr:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		slog.Info("Shutting down metrics-app")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		if err := <-serverErr; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
	}
	return nil
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("application failed", "error", err)
		os.Exit(1)
	}
}
