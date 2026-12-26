package main

import (
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"
)

// newRouter wraps the MCP handler in a small chi router so the binary is deployable behind Kubernetes probes:
//
//   - GET /healthz -> 200 {"status":"ok"} (open; liveness and readiness probes: the binary holds nothing that can be
//     ready later, its pool dials Postgres lazily and a read answers an error while it is down).
//   - / and /mcp -> the MCP Streamable HTTP handler. Both paths are served: the Agent Router rewrites its prefix to
//     /mcp, and a root-mounted endpoint works for a client that dials the Service directly.
//
// The middleware is the fleet observability standard, as the REST router has it (the REST adapter itself is off limits to
// this binary): a request id (a caller's X-Request-Id is kept only when it is a short plain token), a server span named
// after the route, the request-duration instrument, one log line per request (method, route, status, duration, request
// id: never a body, a header or a query value) and a panic recoverer. Probes are kept out of spans, metrics and logs.
// telemetry.Setup must have run before this call (otelchimetric binds the global MeterProvider at construction).
//
// No auth middleware is ever added here.
func newRouter(mcpHandler http.Handler, logger *slog.Logger, serviceName string) http.Handler {
	r := chi.NewRouter()
	r.Use(requestID)
	r.Use(otelchi.Middleware(serviceName, otelchi.WithChiRoutes(r), otelchi.WithFilter(func(r *http.Request) bool { return !isProbe(r) })))
	duration := otelchimetric.NewServerRequestDuration(otelchimetric.NewBaseConfig(serviceName))
	r.Use(func(next http.Handler) http.Handler { return skipProbes(next, duration(next)) })
	r.Use(requestLog(logger))
	r.Use(middleware.Recoverer)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	r.Mount("/mcp", mcpHandler)
	r.Mount("/", mcpHandler)
	return r
}

// isProbe reports whether r is a liveness or readiness probe, which fire every few seconds per pod.
func isProbe(r *http.Request) bool { return r.URL.Path == "/healthz" || r.URL.Path == "/readyz" }

// skipProbes sends a probe to next and every other request to instrumented.
func skipProbes(next, instrumented http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isProbe(r) {
			next.ServeHTTP(w, r)
			return
		}
		instrumented.ServeHTTP(w, r)
	})
}

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,128}$`)

// requestID is chi's RequestID, which takes the caller's X-Request-Id as it comes, after dropping one that is not a short
// plain token: the id is written to the logs.
func requestID(next http.Handler) http.Handler {
	assign := middleware.RequestID(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get(middleware.RequestIDHeader); id != "" && !requestIDPattern.MatchString(id) {
			r.Header.Del(middleware.RequestIDHeader)
		}
		assign.ServeHTTP(w, r)
	})
}

// statusRecorder remembers the status a handler wrote. It keeps the response's Flush: the MCP responses may stream.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// requestLog writes one structured line per request, after it is served.
func requestLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return skipProbes(next, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			if rec.status == 0 {
				rec.status = http.StatusOK
			}
			route := "unmatched"
			if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
				route = rc.RoutePattern()
			}
			logger.LogAttrs(r.Context(), slog.LevelInfo, "request", slog.String("method", r.Method), slog.String("route", route),
				slog.Int("status", rec.status), slog.Duration("duration", time.Since(start)),
				slog.String("request_id", middleware.GetReqID(r.Context())))
		}))
	}
}
