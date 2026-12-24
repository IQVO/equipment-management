package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

const (
	// List: a site's sessions, newest first. The first page and the pages after a position are two statements, so each
	// is a plain comparison for the planner; the optional filters are the ones the listing's callers use.
	listSessions = `SELECT ` + sessionColumns + ` FROM equipment_sessions
		WHERE site = $1 AND ($2::text = '' OR status = $2) AND ($3::text = '' OR associate_id = $3) AND ($4::text = '' OR unit_id = $4)
		ORDER BY started_at DESC, id DESC LIMIT $5`
	listSessionsAfter = `SELECT ` + sessionColumns + ` FROM equipment_sessions
		WHERE site = $1 AND ($2::text = '' OR status = $2) AND ($3::text = '' OR associate_id = $3) AND ($4::text = '' OR unit_id = $4)
		AND (started_at, id) < ($6, $7)
		ORDER BY started_at DESC, id DESC LIMIT $5`

	// ListActive: the sweep's candidates, oldest first, served by the partial index of active sessions.
	listActiveSessions = `SELECT ` + sessionColumns + ` FROM equipment_sessions WHERE site = $1 AND status = 'ACTIVE' AND started_at <= $2
		ORDER BY started_at, id LIMIT $3`

	activeSites = `SELECT DISTINCT site FROM equipment_sessions WHERE status = 'ACTIVE' ORDER BY site`

	countActiveSessions = `SELECT count(*) FROM equipment_sessions WHERE status = 'ACTIVE'`
)

func restoreSessions(rows pgx.Rows) ([]*session.Session, error) {
	snaps, err := collect(rows, scanSession)
	if err != nil {
		return nil, err
	}
	out := make([]*session.Session, 0, len(snaps))
	for _, s := range snaps {
		sess, err := session.Restore(s)
		if err != nil {
			return nil, fmt.Errorf("session %s: %w", s.ID, err)
		}
		out = append(out, sess)
	}
	return out, nil
}

// List implements ports.SessionRepo: newest first (start descending, then id descending), strictly after the
// position.
func (r *SessionRepo) List(ctx context.Context, f repository.SessionFilter) ([]*session.Session, error) {
	if f.Limit < 1 || f.Site == "" {
		return nil, repository.ErrInvalidFilter
	}
	q := queryFor(ctx, r.pool)
	var (
		rows pgx.Rows
		err  error
	)
	args := []any{f.Site.String(), string(f.Status), f.Associate.String(), f.UnitID.String(), f.Limit}
	if f.After == nil {
		rows, err = q.Query(ctx, listSessions, args...)
	} else {
		rows, err = q.Query(ctx, listSessionsAfter, append(args, f.After.StartedAt, f.After.ID.String())...)
	}
	if err != nil {
		return nil, fmt.Errorf("list sessions of %s: %w", f.Site, err)
	}
	out, err := restoreSessions(rows)
	if err != nil {
		return nil, fmt.Errorf("list sessions of %s: %w", f.Site, err)
	}
	return out, nil
}

// ListActive implements ports.SessionRepo: the ACTIVE sessions of the site that started at or before the bound,
// oldest first.
func (r *SessionRepo) ListActive(ctx context.Context, f repository.ActiveFilter) ([]*session.Session, error) {
	if f.Limit < 1 || f.Site == "" {
		return nil, repository.ErrInvalidFilter
	}
	rows, err := queryFor(ctx, r.pool).Query(ctx, listActiveSessions, f.Site.String(), f.StartedAtOrBefore, f.Limit)
	if err != nil {
		return nil, fmt.Errorf("list active sessions of %s: %w", f.Site, err)
	}
	out, err := restoreSessions(rows)
	if err != nil {
		return nil, fmt.Errorf("list active sessions of %s: %w", f.Site, err)
	}
	return out, nil
}

// ActiveSites implements ports.SessionRepo: the sites that have an ACTIVE session, in ascending bytewise order.
func (r *SessionRepo) ActiveSites(ctx context.Context) ([]shared.SiteCode, error) {
	rows, err := queryFor(ctx, r.pool).Query(ctx, activeSites)
	if err != nil {
		return nil, fmt.Errorf("list the sites with active sessions: %w", err)
	}
	sites, err := collect(rows, func(row scanner) (shared.SiteCode, error) {
		var s string
		err := row.Scan(&s)
		return shared.SiteCode(s), err
	})
	if err != nil {
		return nil, fmt.Errorf("list the sites with active sessions: %w", err)
	}
	return sites, nil
}

// CountActive implements ports.SessionRepo.
func (r *SessionRepo) CountActive(ctx context.Context) (int, error) {
	var n int
	if err := queryFor(ctx, r.pool).QueryRow(ctx, countActiveSessions).Scan(&n); err != nil {
		return 0, fmt.Errorf("count the active sessions: %w", err)
	}
	return n, nil
}
