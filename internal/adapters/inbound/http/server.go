// Package http is the REST inbound adapter: every route of apis/openapi.yaml on a chi router, RFC 7807 problem documents
// for every error, the Idempotency-Key middleware on every POST and PUT and the liveness, readiness and metrics
// endpoints. It has no auth middleware (fleet decision 2026-09-11; internal/architecture's
// TestNoAuthMiddlewareReintroduced).
package http

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/riandyrn/otelchi"
	otelchimetric "github.com/riandyrn/otelchi/metric"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// DefaultServiceName names the server spans and metrics when Server.ServiceName is empty.
const DefaultServiceName = "equipment-management"

// Server holds the use cases and the ports the handlers and middleware call.
type Server struct {
	// Service runs every command and query of the types, units, checklists, inspections, sessions and site policy.
	Service *usecases.Service

	// Idempotency and UoW back the Idempotency-Key middleware of every POST and PUT. Both must be set: a router without
	// them refuses to build (NewRouter panics), because an unwrapped command route would silently run twice on a retry.
	Idempotency ports.IdempotencyStore
	UoW         ports.UnitOfWork
	// Now stamps the stored idempotency answers (time.Now when nil).
	Now func() time.Time

	// Readiness backs GET /readyz: the drain gate plus the Postgres check (NewReadiness). Nil means always ready.
	Readiness *Readiness
	// Metrics backs GET /metrics (a Prometheus handler built by cmd/); nil leaves the route unregistered.
	Metrics http.Handler
	// Observe is told about every finished request (route pattern, never the raw path, so labels stay bounded); nil
	// observes nothing.
	Observe func(method, route string, status int, took time.Duration)
	// Logger receives one line per request (method, route pattern, status, duration; never a body or a query value).
	// Nil logs nothing.
	Logger *slog.Logger
	// ServiceName names the server spans and the request-duration histogram.
	ServiceName string
}

// route is one operation of the API: its method, chi pattern, handler and whether it is wrapped by the Idempotency-Key
// middleware. apis/openapi.yaml lists the same set (TestRoutesAndSpecAgree).
type route struct {
	operationID     string
	method, pattern string
	handler         func(*Server) http.HandlerFunc
	// keyed routes are wrapped by the Idempotency-Key middleware; body routes take a JSON body (the media type and the
	// size are checked before the key is looked at). A keyed route without a body refuses one in its handler.
	keyed, body bool
}

const (
	typesPath = "/equipment-types"
	typePath  = typesPath + "/{code}"
	unitsPath = "/sites/{site}/equipment-units"
	unitPath  = unitsPath + "/{code}"

	templatesPath       = "/equipment-checklist-templates"
	templateByIDPath    = templatesPath + "/{template_id}"
	templateVersionPath = templateByIDPath + "/versions/{version}"
	inspectionsPath     = "/equipment-inspections"
	sessionsPath        = "/equipment-sessions"
	siteSessionsPath    = "/sites/{site}/equipment-sessions"
	policyPath          = "/sites/{site}/equipment-policy"
)

// routes is every operation of the API, in the order of the spec. Every POST and PUT is keyed.
var routes = []route{
	{"defineType", http.MethodPost, typesPath, func(s *Server) http.HandlerFunc { return s.handleDefineType }, true, true},
	{"listTypes", http.MethodGet, typesPath, func(s *Server) http.HandlerFunc { return s.handleListTypes }, false, false},
	{"getType", http.MethodGet, typePath, func(s *Server) http.HandlerFunc { return s.handleGetType }, false, false},
	{"redefineType", http.MethodPut, typePath, func(s *Server) http.HandlerFunc { return s.handleRedefineType }, true, true},
	{"registerUnit", http.MethodPost, unitsPath, func(s *Server) http.HandlerFunc { return s.handleRegisterUnit }, true, true},
	{"listUnits", http.MethodGet, unitsPath, func(s *Server) http.HandlerFunc { return s.handleListUnits }, false, false},
	{"getUnit", http.MethodGet, unitPath, func(s *Server) http.HandlerFunc { return s.handleGetUnit }, false, false},
	{"takeUnitOutOfService", http.MethodPost, unitPath + "/out-of-service-periods", func(s *Server) http.HandlerFunc { return s.handleTakeOutOfService }, true, true},
	{"returnUnitToService", http.MethodPost, unitPath + "/returns-to-service", func(s *Server) http.HandlerFunc { return s.handleReturnToService }, true, false},
	{"reportDefect", http.MethodPost, unitPath + "/defect-reports", func(s *Server) http.HandlerFunc { return s.handleReportDefect }, true, false},
	{"startCharging", http.MethodPost, unitPath + "/charging-starts", func(s *Server) http.HandlerFunc { return s.handleStartCharging }, true, false},
	{"endCharging", http.MethodPost, unitPath + "/charging-ends", func(s *Server) http.HandlerFunc { return s.handleEndCharging }, true, false},
	{"publishTemplate", http.MethodPut, templateVersionPath, func(s *Server) http.HandlerFunc { return s.handlePublishTemplate }, true, true},
	{"listTemplates", http.MethodGet, templatesPath, func(s *Server) http.HandlerFunc { return s.handleListTemplates }, false, false},
	{"getLatestTemplate", http.MethodGet, templateByIDPath, func(s *Server) http.HandlerFunc { return s.handleGetLatestTemplate }, false, false},
	{"getTemplateVersion", http.MethodGet, templateVersionPath, func(s *Server) http.HandlerFunc { return s.handleGetTemplateVersion }, false, false},
	{"submitInspection", http.MethodPost, unitPath + "/inspections", func(s *Server) http.HandlerFunc { return s.handleSubmitInspection }, true, true},
	{"listInspections", http.MethodGet, unitPath + "/inspections", func(s *Server) http.HandlerFunc { return s.handleListInspections }, false, false},
	{"getInspection", http.MethodGet, inspectionsPath + "/{id}", func(s *Server) http.HandlerFunc { return s.handleGetInspection }, false, false},
	{"signOn", http.MethodPost, unitPath + "/sessions", func(s *Server) http.HandlerFunc { return s.handleSignOn }, true, true},
	{"signOff", http.MethodPost, sessionsPath + "/{id}/sign-offs", func(s *Server) http.HandlerFunc { return s.handleSignOff }, true, true},
	{"getSession", http.MethodGet, sessionsPath + "/{id}", func(s *Server) http.HandlerFunc { return s.handleGetSession }, false, false},
	{"listSessions", http.MethodGet, siteSessionsPath, func(s *Server) http.HandlerFunc { return s.handleListSessions }, false, false},
	{"getSitePolicy", http.MethodGet, policyPath, func(s *Server) http.HandlerFunc { return s.handleGetPolicy }, false, false},
	{"changeSitePolicy", http.MethodPut, policyPath, func(s *Server) http.HandlerFunc { return s.handleChangePolicy }, true, true},
}

// NewRouter builds the chi router for every route of apis/openapi.yaml.
func NewRouter(s *Server) http.Handler {
	keyed := s.keyed() // first: a router without a store refuses to build
	if s.Service == nil {
		panic("http: the router needs the use cases")
	}
	r := chi.NewRouter()
	name := s.ServiceName
	if name == "" {
		name = DefaultServiceName
	}
	r.Use(requestID)
	r.Use(s.observe)
	r.Use(apiHeaders)
	r.Use(otelchi.Middleware(name, otelchi.WithChiRoutes(r), otelchi.WithFilter(func(r *http.Request) bool { return !isProbe(r) })))
	duration := otelchimetric.NewServerRequestDuration(otelchimetric.NewBaseConfig(name))
	r.Use(func(next http.Handler) http.Handler { return skipProbes(next, duration(next)) })
	r.Use(s.requestLog)
	r.Use(recoverPanic)
	// A NUL (U+0000) in the path, the query or a body is a uniform client error, never a Postgres 22021 -> 500; it
	// runs before the route-scoped idempotency middleware so a rejected request never records its key.
	r.Use(rejectNUL)
	r.Use(rejectBadQuery)
	r.Get("/healthz", handleHealthz)
	r.Get("/readyz", s.handleReadyz)
	if s.Metrics != nil {
		r.Method(http.MethodGet, "/metrics", s.Metrics)
	}
	for _, rt := range routes {
		h := rt.handler(s)
		switch {
		case rt.keyed && rt.body:
			r.With(bodyRules, keyed).Method(rt.method, rt.pattern, h)
		case rt.keyed:
			r.With(keyed).Method(rt.method, rt.pattern, h)
		default:
			r.Method(rt.method, rt.pattern, h)
		}
	}
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { writeProblem(w, r, notFoundResource, "no such path") })
	r.MethodNotAllowed(methodNotAllowedFor(r))
	return r
}

// keyed returns the Idempotency-Key middleware; it panics without a store, so the shipped router can never run a
// command route unwrapped.
func (s *Server) keyed() func(http.Handler) http.Handler {
	if s.Idempotency == nil || s.UoW == nil {
		panic("http: the router needs an idempotency store and a unit of work")
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	m := &idempotency{store: s.Idempotency, uow: s.UoW, now: now}
	return m.wrap
}
