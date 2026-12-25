package http

import (
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// statusRecorder remembers the status a handler wrote.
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

// routePattern is the chi pattern the request matched, or "unmatched".
func routePattern(r *http.Request) string {
	if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
		return rc.RoutePattern()
	}
	return "unmatched"
}

// isProbe reports whether r is a liveness or readiness probe, which fire every few seconds per pod and are kept out
// of traces, RED metrics and request logs.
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

// requestID is chi's RequestID, which takes the caller's X-Request-Id as it comes, after dropping one that is not a
// short plain token: the id is written to the logs.
func requestID(next http.Handler) http.Handler {
	assign := middleware.RequestID(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get(middleware.RequestIDHeader); id != "" && !requestIDPattern.MatchString(id) {
			r.Header.Del(middleware.RequestIDHeader)
		}
		assign.ServeHTTP(w, r)
	})
}

// observe reports each finished request to Server.Observe by route pattern.
func (s *Server) observe(next http.Handler) http.Handler {
	if s.Observe == nil {
		return next
	}
	return skipProbes(next, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		s.Observe(r.Method, routePattern(r), rec.status, time.Since(start))
	}))
}

// requestLog writes one structured line per request: method, route pattern, status and duration. It never logs a body,
// a header or a query value.
func (s *Server) requestLog(next http.Handler) http.Handler {
	if s.Logger == nil {
		return next
	}
	return skipProbes(next, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		s.Logger.LogAttrs(r.Context(), slog.LevelInfo, "request", slog.String("method", r.Method), slog.String("route", routePattern(r)),
			slog.Int("status", rec.status), slog.Duration("duration", time.Since(start)),
			slog.String("request_id", middleware.GetReqID(r.Context())))
	}))
}

// recoverPanic turns a handler panic into a 500 problem; the panic value is logged, never echoed.
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p) // net/http aborts the connection and stays quiet about it
				}
				slog.ErrorContext(r.Context(), "handler panicked", "method", logReplacer.Replace(r.Method), "path", logReplacer.Replace(r.URL.Path))
				writeProblem(w, r, internalProblem, internalProblem.detail)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
