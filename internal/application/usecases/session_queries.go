package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// GetSession returns the session with the id, active or ended. An id that is not a UUID names nothing and is a
// not-found.
func (s *Service) GetSession(ctx context.Context, id string) (views.SessionView, error) {
	sid, err := shared.NewSessionID(id)
	if err != nil {
		return views.SessionView{}, err
	}
	sess, err := s.d.Sessions.Get(ctx, sid)
	if err != nil {
		return views.SessionView{}, notFound(err, "session "+sid.String())
	}
	return toSessionView(sess), nil
}

// GetActiveSessionForUnit returns the ACTIVE session on the unit of the site. A unit that does not exist is a
// not-found; one nobody is signed on to is ErrNoActiveSession.
func (s *Service) GetActiveSessionForUnit(ctx context.Context, site, code string) (views.SessionView, error) {
	st, uc, err := unitKey(site, code)
	if err != nil {
		return views.SessionView{}, err
	}
	u, err := s.d.Units.GetByKey(ctx, st, uc)
	if err != nil {
		return views.SessionView{}, notFound(err, unitWhat(st, uc))
	}
	sess, err := s.d.Sessions.ActiveByUnit(ctx, u.ID())
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return views.SessionView{}, fmt.Errorf("%w: %s", ErrNoActiveSession, unitWhat(st, uc))
		}
		return views.SessionView{}, err
	}
	return toSessionView(sess), nil
}

// ListSessions returns a page of the sessions of a site, newest first, optionally of one status, one associate or one
// unit: "what am I signed on to" is the associate with status ACTIVE. A unit that does not exist is a not-found.
func (s *Service) ListSessions(ctx context.Context, q ListSessionsQuery) (views.Page[views.SessionView], error) {
	none := views.Page[views.SessionView]{}
	f, limit, err := s.sessionFilter(ctx, q)
	if err != nil {
		return none, err
	}
	rows, err := s.d.Sessions.List(ctx, f)
	if err != nil {
		return none, err
	}
	page, more := paging.Trim(rows, limit)
	out := views.Page[views.SessionView]{Items: make([]views.SessionView, 0, len(page))}
	for _, sess := range page {
		out.Items = append(out.Items, toSessionView(sess))
	}
	if more {
		out.NextCursor = sessionToken(page[len(page)-1])
	}
	return out, nil
}

// sessionFilter validates the query and turns it into the repository's filter, asking for one row more than the page.
func (s *Service) sessionFilter(ctx context.Context, q ListSessionsQuery) (repository.SessionFilter, int, error) {
	st, err := shared.NewSiteCode(q.Site)
	if err != nil {
		return repository.SessionFilter{}, 0, err
	}
	f := repository.SessionFilter{Site: st}
	if q.Status != "" {
		if f.Status = session.Status(q.Status); !f.Status.Valid() {
			return f, 0, invalidQuery(fmt.Errorf("status %q is not ACTIVE or ENDED", q.Status))
		}
	}
	if q.AssociateID != "" {
		if f.Associate, err = shared.NewAssociateID(q.AssociateID); err != nil {
			return f, 0, err
		}
	}
	limit, fetch, err := pageSize(q.Limit)
	if err != nil {
		return f, 0, err
	}
	if f.After, err = sessionCursor(q.Cursor); err != nil {
		return f, 0, err
	}
	f.Limit = fetch
	if q.UnitCode != "" {
		uc, err := shared.NewUnitCode(q.UnitCode)
		if err != nil {
			return f, 0, err
		}
		u, err := s.d.Units.GetByKey(ctx, st, uc)
		if err != nil {
			return f, 0, notFound(err, unitWhat(st, uc))
		}
		f.UnitID = u.ID()
	}
	return f, limit, nil
}

func sessionCursor(token string) (*repository.SessionAfter, error) {
	if token == "" {
		return nil, nil
	}
	parts, err := paging.Decode(token, 2)
	if err != nil {
		return nil, invalidQuery(err)
	}
	at, perr := time.Parse(time.RFC3339Nano, parts[0])
	id := shared.SessionID(parts[1])
	if perr != nil || !id.Valid() {
		return nil, invalidQuery(paging.ErrInvalidCursor)
	}
	return &repository.SessionAfter{StartedAt: at, ID: id}, nil
}

func sessionToken(s *session.Session) string {
	return paging.Encode(s.StartedAt().UTC().Format(time.RFC3339Nano), s.ID().String())
}

// CountActiveSessions returns how many sessions are ACTIVE, at every site: the gauge the sweep loop reports.
func (s *Service) CountActiveSessions(ctx context.Context) (int, error) {
	return s.d.Sessions.CountActive(ctx)
}
