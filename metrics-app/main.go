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

// notFound is the handler name of the requests matching no route: 404 and
// 405 answered by the mux, and its path-cleaning redirects.
const notFound = "NotFound"

// methods are the HTTP methods reported as is in the "method" label of the
// metrics. Any other method is reported as "other": clients choose the
// method, so it must not create an unbounded number of series.
var methods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true,
	http.MethodPut: true, http.MethodPatch: true, http.MethodDelete: true,
	http.MethodConnect: true, http.MethodOptions: true, http.MethodTrace: true,
}

// route declares one HTTP endpoint. The route table is the single source of
// truth: it drives the serve mux, the "handler" label of the metrics, the
// "handler" field of the access logs and the access-log exemption of health
// checks, so adding a route is a one-line change.
type route struct {
	name    string // handler name, used as metrics label and log field
	pattern string // net/http routing pattern (method + path)
	handler http.HandlerFunc
	quiet   bool // true to omit the access log entry (health checks)
}

// app wires the HTTP handlers, the Prometheus registry and the middlewares.
type app struct {
	hostname       string
	version        string
	buildDate      string
	handler        http.Handler   // complete middleware chain, ready to serve
	mux            *http.ServeMux // routes the requests to the route handlers
	promHandler    http.Handler   // Prometheus exposition
	fakeLoad       prometheus.Gauge
	requests       *prometheus.CounterVec
	duration       *prometheus.HistogramVec
	routeByPattern map[string]route // routing pattern -> route
	accessLogger   *slog.Logger
}

// routes returns the HTTP contract of the application: the one of the
// reference binary, minus the /trollolo routes backed by Redis.
func (a *app) routes() []route {
	return []route{
		{name: "Default", pattern: "GET /{$}", handler: a.defaultHandler},
		{name: "Healthz", pattern: "GET /healthz", handler: a.healthzHandler, quiet: true},
		{name: "Sickz", pattern: "GET /sickz", handler: a.sickzHandler},
		{name: "Version", pattern: "GET /version", handler: a.versionHandler},
		{name: "Metrics", pattern: "GET /metrics", handler: a.promHandler.ServeHTTP},
	}
}

// newApp builds the application: handlers, middlewares and a dedicated
// Prometheus registry. Everything is injected, which keeps the handlers
// testable without global state.
func newApp(hostname, version, buildDate string, accessLogger *slog.Logger) *app {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	a := &app{
		hostname:       hostname,
		version:        version,
		buildDate:      buildDate,
		accessLogger:   accessLogger,
		mux:            http.NewServeMux(),
		routeByPattern: make(map[string]route),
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

	for _, rt := range a.routes() {
		a.mux.HandleFunc(rt.pattern, rt.handler)
		a.routeByPattern[rt.pattern] = rt
	}

	a.handler = a.instrument(a.mux)
	return a
}

// routeFor returns the route serving r. Requests matching no route (404, 405
// and redirects answered by the mux) get a route named "NotFound", which is
// never quiet.
func (a *app) routeFor(r *http.Request) route {
	_, pattern := a.mux.Handler(r)
	if rt, ok := a.routeByPattern[pattern]; ok {
		return rt
	}
	return route{name: notFound}
}

// methodLabel returns the value of the "method" label for method.
func methodLabel(method string) string {
	if methods[method] {
		return strings.ToLower(method)
	}
	return "other"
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
	if err := json.NewEncoder(w).Encode(map[string]any{
		"commit_hash": a.version,
		"build_date":  parseBuildDate(a.buildDate),
	}); err != nil {
		slog.Warn("write /version response", "error", err)
	}
}

// parseBuildDate converts buildDate, a Unix timestamp (SOURCE_DATE_EPOCH)
// or "unknown" for local builds, to an integer. It falls back to 0.
func parseBuildDate(buildDate string) int64 {
	ts, err := strconv.ParseInt(buildDate, 10, 64)
	if err != nil {
		return 0
	}
	return ts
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

// Unwrap gives http.ResponseController access to the wrapped writer.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// newLogger builds a JSON logger whose keys are aligned with the format
// produced by the reference application. It is used for the access logs and
// for the application logs, so stdout carries a single log format.
func newLogger(output io.Writer) *slog.Logger {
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

// instrument wraps every request - including the 404 and 405 answered by
// the mux - with:
//   - the request counter and the duration histogram, labeled by status
//     code, handler and HTTP method;
//   - one structured access log line, with the same fields as the reference
//     application. Health checks are silenced to keep the log stream readable.
func (a *app) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rt := a.routeFor(r)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		elapsed := time.Since(start)

		a.duration.WithLabelValues(rt.name).Observe(elapsed.Seconds())
		a.requests.WithLabelValues(strconv.Itoa(sw.status), rt.name, methodLabel(r.Method)).Inc()
		if rt.quiet {
			return
		}
		a.accessLogger.Info("API call",
			"@marker", []string{"sourcecode", "golang"},
			"appname", "/app",
			"duration_ns", elapsed.Nanoseconds(),
			"handler", rt.name,
			"hostname", a.hostname,
			"method", r.Method,
			"remote_addr", r.RemoteAddr,
			"request_url", r.URL.RequestURI(),
		)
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
	a := newApp(hostname, version, buildDate, slog.Default())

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
	slog.SetDefault(newLogger(os.Stdout))
	if err := run(); err != nil {
		slog.Error("application failed", "error", err)
		os.Exit(1)
	}
}
