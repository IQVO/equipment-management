package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// SessionRepo is the pgx-backed ports.SessionRepo. Two partial unique indexes on ACTIVE rows are the store's
// backstop of the sign-on: one associate on a unit, one unit for an associate.
type SessionRepo struct{ pool *pgxpool.Pool }

// NewSessionRepo constructs a SessionRepo over pool.
func NewSessionRepo(pool *pgxpool.Pool) *SessionRepo { return &SessionRepo{pool: pool} }

const (
	sessionColumns = `id, unit_id, site, unit_code, type_code, associate_id, station_id, capabilities, positions, max_load_kg,
		status, started_at, ended_at, ended_reason, version`

	sessionByID          = `SELECT ` + sessionColumns + ` FROM equipment_sessions WHERE id = $1`
	sessionByIDForUpdate = sessionByID + ` FOR UPDATE`

	activeByUnit          = `SELECT ` + sessionColumns + ` FROM equipment_sessions WHERE unit_id = $1 AND status = 'ACTIVE'`
	activeByUnitForUpdate = activeByUnit + ` FOR UPDATE`

	activeByAssociate = `SELECT ` + sessionColumns + ` FROM equipment_sessions WHERE associate_id = $1 AND status = 'ACTIVE'`

	insertSession = `INSERT INTO equipment_sessions (` + sessionColumns + `)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) ON CONFLICT DO NOTHING`
	updateSession = `UPDATE equipment_sessions SET unit_id = $2, site = $3, unit_code = $4, type_code = $5, associate_id = $6,
		station_id = $7, capabilities = $8, positions = $9, max_load_kg = $10, status = $11, started_at = $12, ended_at = $13,
		ended_reason = $14, version = $15 WHERE id = $1 AND version = $16`

	// refusedInsert tells which rule a refused insert broke: the id, the unit's active session, the associate's.
	refusedInsert = `SELECT EXISTS (SELECT 1 FROM equipment_sessions WHERE id = $1),
		EXISTS (SELECT 1 FROM equipment_sessions WHERE unit_id = $2 AND status = 'ACTIVE'),
		EXISTS (SELECT 1 FROM equipment_sessions WHERE associate_id = $3 AND status = 'ACTIVE')`
)

// The names of the two partial unique indexes.
const (
	onePerUnit      = "equipment_sessions_one_active_per_unit"
	onePerAssociate = "equipment_sessions_one_active_per_associate"
)

func scanSession(row scanner) (session.Snapshot, error) {
	var (
		s       session.Snapshot
		caps    []string
		started time.Time
		endedAt *time.Time
	)
	if err := row.Scan(&s.ID, &s.UnitID, &s.Site, &s.UnitCode, &s.TypeCode, &s.AssociateID, &s.StationID, &caps, &s.Positions,
		&s.MaxLoadKg, &s.Status, &started, &endedAt, &s.EndedReason, &s.Version); err != nil {
		return s, err
	}
	if len(caps) > 0 {
		s.Capabilities = caps
	}
	s.StartedAt, s.EndedAt = utc(started), utcOrNil(endedAt)
	return s, nil
}

func sessionArgs(s session.Snapshot) []any {
	caps := s.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return []any{s.ID, s.UnitID, s.Site, s.UnitCode, s.TypeCode, s.AssociateID, s.StationID, caps, s.Positions, s.MaxLoadKg,
		s.Status, s.StartedAt, s.EndedAt, s.EndedReason, s.Version}
}

// Save implements ports.SessionRepo. An insert that meets the id of a row, and an update whose stored version is not
// the expected one, are repository.ErrConcurrentUpdate. An ACTIVE insert for a unit or an associate that has an
// active session is repository.ErrUnitHasActiveSession or repository.ErrAssociateHasActiveSession, the unit's
// first: the insert does nothing on any conflict (waiting for a racing insert to commit first), and the rules are
// read back in that order, so the answer does not depend on which index the database checks first.
func (r *SessionRepo) Save(ctx context.Context, sess *session.Session, expectedVersion int64) error {
	s := sess.Snapshot()
	q := queryFor(ctx, r.pool)
	if expectedVersion == 0 {
		tag, err := q.Exec(ctx, insertSession, sessionArgs(s)...)
		if err != nil {
			return fmt.Errorf("insert session %s: %w", s.ID, err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		var idTaken, unitTaken, associateTaken bool
		if err := q.QueryRow(ctx, refusedInsert, s.ID, s.UnitID, s.AssociateID).Scan(&idTaken, &unitTaken, &associateTaken); err != nil {
			return fmt.Errorf("insert session %s: %w", s.ID, err)
		}
		active := s.Status == string(session.StatusActive)
		switch {
		case idTaken:
			return repository.ErrConcurrentUpdate
		case active && unitTaken:
			return repository.ErrUnitHasActiveSession
		case active && associateTaken:
			return repository.ErrAssociateHasActiveSession
		}
		// The row that blocked the insert is gone: it rolled back or ended in between. The caller may retry.
		return repository.ErrConcurrentUpdate
	}
	tag, err := q.Exec(ctx, updateSession, append(sessionArgs(s), expectedVersion)...)
	switch violatedConstraint(err) {
	case onePerUnit:
		return repository.ErrUnitHasActiveSession
	case onePerAssociate:
		return repository.ErrAssociateHasActiveSession
	}
	if err != nil {
		return fmt.Errorf("update session %s: %w", s.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}

// one reads one session, taking the row lock of a locking read after the lock-order check.
func (r *SessionRepo) one(ctx context.Context, mode lockMode, what, sql string, args ...any) (*session.Session, error) {
	if mode.locks() {
		if err := beforeLock(ctx, rankSession); err != nil {
			return nil, err
		}
	}
	s, err := scanSession(queryFor(ctx, r.pool).QueryRow(ctx, sql, args...))
	if miss(err) {
		return nil, notFound(what)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	if mode.locks() {
		if err := afterLock(ctx, rankSession, s.ID); err != nil {
			return nil, err
		}
	}
	sess, err := session.Restore(s)
	if err != nil {
		return nil, fmt.Errorf("session %s: %w", s.ID, err)
	}
	return sess, nil
}

// Get implements ports.SessionRepo.
func (r *SessionRepo) Get(ctx context.Context, id shared.SessionID) (*session.Session, error) {
	return r.one(ctx, lockNone, "session "+id.String(), sessionByID, id.String())
}

// GetForUpdate implements ports.SessionRepo: the row is locked for update until the unit of work ends.
func (r *SessionRepo) GetForUpdate(ctx context.Context, id shared.SessionID) (*session.Session, error) {
	return r.one(ctx, lockUpdate, "session "+id.String(), sessionByIDForUpdate, id.String())
}

// ActiveByUnit implements ports.SessionRepo.
func (r *SessionRepo) ActiveByUnit(ctx context.Context, unit shared.UnitID) (*session.Session, error) {
	return r.one(ctx, lockNone, "active session of unit "+unit.String(), activeByUnit, unit.String())
}

// ActiveByUnitForUpdate implements ports.SessionRepo.
func (r *SessionRepo) ActiveByUnitForUpdate(ctx context.Context, unit shared.UnitID) (*session.Session, error) {
	return r.one(ctx, lockUpdate, "active session of unit "+unit.String(), activeByUnitForUpdate, unit.String())
}

// ActiveByAssociate implements ports.SessionRepo.
func (r *SessionRepo) ActiveByAssociate(ctx context.Context, associate shared.AssociateID) (*session.Session, error) {
	return r.one(ctx, lockNone, "active session of associate "+associate.String(), activeByAssociate, associate.String())
}
