package usecases

import (
	"context"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// ReadDeps are the ports of a Reader: the four repositories the six reads below touch, and nothing else. There is no
// unit of work, clock, id generator, event sink, licence port or checklist-writing port to hand it.
type ReadDeps struct {
	Units     ports.UnitRepo
	Policies  ports.PolicyRepo
	Sessions  ports.SessionRepo
	Templates ports.TemplateRepo
}

// Reader is the read-only face of the Service: the queries the MCP server answers, and no command. It holds a Service
// built from ReadDeps only, so a read it delegates to cannot reach a port that writes (the others are nil). Its method
// set is the surface of cmd/mcp and a test pins it.
type Reader struct{ s *Service }

// NewReader returns a Reader over the read ports.
func NewReader(d ReadDeps) *Reader {
	return &Reader{s: NewService(Deps{Units: d.Units, Policies: d.Policies, Sessions: d.Sessions, Templates: d.Templates})}
}

// GetUnit is Service.GetUnit.
func (r *Reader) GetUnit(ctx context.Context, site, code string) (views.UnitView, error) {
	return r.s.GetUnit(ctx, site, code)
}

// ListUnits is Service.ListUnits.
func (r *Reader) ListUnits(ctx context.Context, q ListUnitsQuery) (views.Page[views.UnitView], error) {
	return r.s.ListUnits(ctx, q)
}

// GetSession is Service.GetSession.
func (r *Reader) GetSession(ctx context.Context, id string) (views.SessionView, error) {
	return r.s.GetSession(ctx, id)
}

// ListSessions is Service.ListSessions.
func (r *Reader) ListSessions(ctx context.Context, q ListSessionsQuery) (views.Page[views.SessionView], error) {
	return r.s.ListSessions(ctx, q)
}

// GetSitePolicy is Service.GetSitePolicy.
func (r *Reader) GetSitePolicy(ctx context.Context, site string) (views.PolicyView, error) {
	return r.s.GetSitePolicy(ctx, site)
}

// GetTemplate is Service.GetTemplate.
func (r *Reader) GetTemplate(ctx context.Context, id string, version int) (views.TemplateView, error) {
	return r.s.GetTemplate(ctx, id, version)
}
