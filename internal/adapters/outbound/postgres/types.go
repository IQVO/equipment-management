package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// TypeRepo is the pgx-backed ports.TypeRepo.
type TypeRepo struct{ pool *pgxpool.Pool }

// NewTypeRepo constructs a TypeRepo over pool.
func NewTypeRepo(pool *pgxpool.Pool) *TypeRepo { return &TypeRepo{pool: pool} }

const typeColumns = `code, name, class, capabilities, max_load_kg, max_lift_height_dm, positions, licence_qualification,
	requires_pre_use_check, template_id, template_version, version`

const (
	typeByCode          = `SELECT ` + typeColumns + ` FROM equipment_types WHERE code = $1`
	typeByCodeForShare  = typeByCode + ` FOR SHARE`
	typeByCodeForUpdate = typeByCode + ` FOR UPDATE`

	insertType = `INSERT INTO equipment_types (` + typeColumns + `)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT DO NOTHING`
	updateType = `UPDATE equipment_types SET name = $2, class = $3, capabilities = $4, max_load_kg = $5, max_lift_height_dm = $6,
		positions = $7, licence_qualification = $8, requires_pre_use_check = $9, template_id = $10, template_version = $11, version = $12
		WHERE code = $1 AND version = $13`

	listTypes = `SELECT ` + typeColumns + ` FROM equipment_types WHERE ($1::text = '' OR class = $1) AND code > $2 ORDER BY code LIMIT $3`
)

func scanType(row scanner) (equipment.TypeSnapshot, error) {
	var s equipment.TypeSnapshot
	err := row.Scan(&s.Code, &s.Name, &s.Class, &s.Capabilities, &s.MaxLoadKg, &s.MaxLiftHeightDm, &s.Positions, &s.Licence,
		&s.RequiresPreUseCheck, &s.TemplateID, &s.TemplateVersion, &s.Version)
	return s, err
}

func typeArgs(s equipment.TypeSnapshot) []any {
	caps := s.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return []any{s.Code, s.Name, s.Class, caps, s.MaxLoadKg, s.MaxLiftHeightDm, s.Positions, s.Licence,
		s.RequiresPreUseCheck, s.TemplateID, s.TemplateVersion, s.Version}
}

// Save implements ports.TypeRepo. An insert that meets a row with the code, and an update whose stored version is
// not the expected one, are repository.ErrConcurrentUpdate.
func (r *TypeRepo) Save(ctx context.Context, t *equipment.Type, expectedVersion int64) error {
	s := t.Snapshot()
	q := queryFor(ctx, r.pool)
	var rows int64
	if expectedVersion == 0 {
		tag, err := q.Exec(ctx, insertType, typeArgs(s)...)
		if err != nil {
			return fmt.Errorf("insert type %s: %w", s.Code, err)
		}
		rows = tag.RowsAffected()
	} else {
		tag, err := q.Exec(ctx, updateType, append(typeArgs(s), expectedVersion)...)
		if err != nil {
			return fmt.Errorf("update type %s: %w", s.Code, err)
		}
		rows = tag.RowsAffected()
	}
	if rows == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}

func (r *TypeRepo) get(ctx context.Context, code shared.TypeCode, mode lockMode) (*equipment.Type, error) {
	if mode.locks() {
		if err := beforeLock(ctx, rankType); err != nil {
			return nil, err
		}
	}
	s, err := scanType(queryFor(ctx, r.pool).QueryRow(ctx, mode.pick(typeByCode, typeByCodeForShare, typeByCodeForUpdate), code.String()))
	if miss(err) {
		return nil, notFound("type " + code.String())
	}
	if err != nil {
		return nil, fmt.Errorf("read type %s: %w", code, err)
	}
	if mode.locks() {
		if err := afterLock(ctx, rankType, s.Code); err != nil {
			return nil, err
		}
	}
	t, err := equipment.RestoreType(s)
	if err != nil {
		return nil, fmt.Errorf("type %s: %w", s.Code, err)
	}
	return t, nil
}

// Get implements ports.TypeRepo.
func (r *TypeRepo) Get(ctx context.Context, code shared.TypeCode) (*equipment.Type, error) {
	return r.get(ctx, code, lockNone)
}

// GetForUpdate implements ports.TypeRepo: the row is locked for update until the unit of work ends.
func (r *TypeRepo) GetForUpdate(ctx context.Context, code shared.TypeCode) (*equipment.Type, error) {
	return r.get(ctx, code, lockUpdate)
}

// GetForShare implements ports.TypeRepo: a unit registered under this type waits for a change of the type that is
// in progress, and a change of the type waits for it.
func (r *TypeRepo) GetForShare(ctx context.Context, code shared.TypeCode) (*equipment.Type, error) {
	return r.get(ctx, code, lockShare)
}

// List implements ports.TypeRepo.
func (r *TypeRepo) List(ctx context.Context, f repository.TypeFilter) ([]*equipment.Type, error) {
	if f.Limit < 1 {
		return nil, repository.ErrInvalidFilter
	}
	rows, err := queryFor(ctx, r.pool).Query(ctx, listTypes, string(f.Class), f.After.String(), f.Limit)
	if err != nil {
		return nil, fmt.Errorf("list types: %w", err)
	}
	snaps, err := collect(rows, scanType)
	if err != nil {
		return nil, fmt.Errorf("list types: %w", err)
	}
	out := make([]*equipment.Type, 0, len(snaps))
	for _, s := range snaps {
		t, err := equipment.RestoreType(s)
		if err != nil {
			return nil, fmt.Errorf("type %s: %w", s.Code, err)
		}
		out = append(out, t)
	}
	return out, nil
}
