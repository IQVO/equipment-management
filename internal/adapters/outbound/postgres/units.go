package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// UnitRepo is the pgx-backed ports.UnitRepo.
type UnitRepo struct{ pool *pgxpool.Pool }

// NewUnitRepo constructs a UnitRepo over pool.
func NewUnitRepo(pool *pgxpool.Pool) *UnitRepo { return &UnitRepo{pool: pool} }

const unitColumns = `id, site, code, type_code, status, out_of_service_reason, out_of_service_since, last_pass_at, version`

const (
	unitByID          = `SELECT ` + unitColumns + ` FROM equipment_units WHERE id = $1`
	unitByIDForUpdate = unitByID + ` FOR UPDATE`

	unitByKey          = `SELECT ` + unitColumns + ` FROM equipment_units WHERE site = $1 AND code = $2`
	unitByKeyForUpdate = unitByKey + ` FOR UPDATE`

	insertUnit = `INSERT INTO equipment_units (` + unitColumns + `)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT DO NOTHING`
	unitIDExists = `SELECT EXISTS (SELECT 1 FROM equipment_units WHERE id = $1)`
	updateUnit   = `UPDATE equipment_units SET site = $2, code = $3, type_code = $4, status = $5, out_of_service_reason = $6,
		out_of_service_since = $7, last_pass_at = $8, version = $9 WHERE id = $1 AND version = $10`

	anyUnitOfType = `SELECT EXISTS (SELECT 1 FROM equipment_units WHERE type_code = $1)`

	listUnits = `SELECT ` + unitColumns + ` FROM equipment_units
		WHERE site = $1 AND ($2::text = '' OR type_code = $2) AND ($3::text = '' OR status = $3) AND code > $4
		ORDER BY code LIMIT $5`
)

// naturalKey is the name of the unique constraint on (site, code).
const naturalKey = "equipment_units_natural_key"

func scanUnit(row scanner) (equipment.UnitSnapshot, error) {
	var (
		s     equipment.UnitSnapshot
		since *time.Time
		pass  *time.Time
	)
	if err := row.Scan(&s.ID, &s.Site, &s.Code, &s.TypeCode, &s.Status, &s.OutOfServiceReason, &since, &pass, &s.Version); err != nil {
		return s, err
	}
	if since != nil {
		s.OutOfServiceSince = utc(*since)
	}
	s.LastPassAt = utcOrNil(pass)
	return s, nil
}

func unitArgs(s equipment.UnitSnapshot) []any {
	return []any{s.ID, s.Site, s.Code, s.TypeCode, s.Status, s.OutOfServiceReason, nilIfZero(s.OutOfServiceSince), s.LastPassAt, s.Version}
}

// Save implements ports.UnitRepo. An insert that meets the id of another row is repository.ErrConcurrentUpdate, one
// that meets only the natural key of another unit is repository.ErrUnitAlreadyRegistered, and an update whose stored
// version is not the expected one is repository.ErrConcurrentUpdate. A writer that races for a key waits for the
// first one to commit and then gets the refusal.
func (r *UnitRepo) Save(ctx context.Context, u *equipment.Unit, expectedVersion int64) error {
	s := u.Snapshot()
	q := queryFor(ctx, r.pool)
	if expectedVersion == 0 {
		tag, err := q.Exec(ctx, insertUnit, unitArgs(s)...)
		if err != nil {
			return fmt.Errorf("insert unit %s: %w", s.ID, err)
		}
		if tag.RowsAffected() == 1 {
			return nil
		}
		var idTaken bool
		if err := q.QueryRow(ctx, unitIDExists, s.ID).Scan(&idTaken); err != nil {
			return fmt.Errorf("insert unit %s: %w", s.ID, err)
		}
		if idTaken {
			return repository.ErrConcurrentUpdate
		}
		return repository.ErrUnitAlreadyRegistered
	}
	args := unitArgs(s)
	tag, err := q.Exec(ctx, updateUnit, append(args[:9:9], expectedVersion)...)
	if violatedConstraint(err) == naturalKey {
		return repository.ErrUnitAlreadyRegistered
	}
	if err != nil {
		return fmt.Errorf("update unit %s: %w", s.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}

// one reads one row and applies the lock rule: the rank is checked before a locking statement runs and the
// key of the row it locked after.
func (r *UnitRepo) one(ctx context.Context, mode lockMode, what, sql string, args ...any) (*equipment.Unit, error) {
	if mode.locks() {
		if err := beforeLock(ctx, rankUnit); err != nil {
			return nil, err
		}
	}
	s, err := scanUnit(queryFor(ctx, r.pool).QueryRow(ctx, sql, args...))
	if miss(err) {
		return nil, notFound(what)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	if mode.locks() {
		if err := afterLock(ctx, rankUnit, s.ID); err != nil {
			return nil, err
		}
	}
	u, err := equipment.RestoreUnit(s)
	if err != nil {
		return nil, fmt.Errorf("unit %s: %w", s.ID, err)
	}
	return u, nil
}

// Get implements ports.UnitRepo.
func (r *UnitRepo) Get(ctx context.Context, id shared.UnitID) (*equipment.Unit, error) {
	return r.one(ctx, lockNone, "unit "+id.String(), unitByID, id.String())
}

// GetForUpdate implements ports.UnitRepo: the row is locked for update until the unit of work ends.
func (r *UnitRepo) GetForUpdate(ctx context.Context, id shared.UnitID) (*equipment.Unit, error) {
	return r.one(ctx, lockUpdate, "unit "+id.String(), unitByIDForUpdate, id.String())
}

// GetByKey implements ports.UnitRepo.
func (r *UnitRepo) GetByKey(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (*equipment.Unit, error) {
	return r.one(ctx, lockNone, fmt.Sprintf("unit %s at %s", code, site), unitByKey, site.String(), code.String())
}

// GetByKeyForUpdate implements ports.UnitRepo.
func (r *UnitRepo) GetByKeyForUpdate(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (*equipment.Unit, error) {
	return r.one(ctx, lockUpdate, fmt.Sprintf("unit %s at %s", code, site), unitByKeyForUpdate, site.String(), code.String())
}

// List implements ports.UnitRepo.
func (r *UnitRepo) List(ctx context.Context, f repository.UnitFilter) ([]*equipment.Unit, error) {
	if f.Limit < 1 || f.Site == "" {
		return nil, repository.ErrInvalidFilter
	}
	rows, err := queryFor(ctx, r.pool).Query(ctx, listUnits, f.Site.String(), f.TypeCode.String(), string(f.Status), f.After.String(), f.Limit)
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}
	snaps, err := collect(rows, scanUnit)
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}
	out := make([]*equipment.Unit, 0, len(snaps))
	for _, s := range snaps {
		u, err := equipment.RestoreUnit(s)
		if err != nil {
			return nil, fmt.Errorf("unit %s: %w", s.ID, err)
		}
		out = append(out, u)
	}
	return out, nil
}

// AnyOfType implements ports.UnitRepo.
func (r *UnitRepo) AnyOfType(ctx context.Context, code shared.TypeCode) (bool, error) {
	var found bool
	if err := queryFor(ctx, r.pool).QueryRow(ctx, anyUnitOfType, code.String()).Scan(&found); err != nil {
		return false, fmt.Errorf("units of type %s: %w", code, err)
	}
	return found, nil
}
