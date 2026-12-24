package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// LicenceRepo is the pgx-backed ports.LicenceRepo: the local copy of the licences, one row per associate and
// qualification.
type LicenceRepo struct{ pool *pgxpool.Pool }

// NewLicenceRepo constructs a LicenceRepo over pool.
func NewLicenceRepo(pool *pgxpool.Pool) *LicenceRepo { return &LicenceRepo{pool: pool} }

const (
	licenceColumns = `associate_id, qualification, valid_from, valid_until, revoked, revoked_at, version`

	licenceByKey          = `SELECT ` + licenceColumns + ` FROM licence_standings WHERE associate_id = $1 AND qualification = $2`
	licenceByKeyForShare  = licenceByKey + ` FOR SHARE`
	licenceByKeyForUpdate = licenceByKey + ` FOR UPDATE`

	insertLicence = `INSERT INTO licence_standings (` + licenceColumns + `) VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`
	updateLicence = `UPDATE licence_standings SET valid_from = $3, valid_until = $4, revoked = $5, revoked_at = $6, version = $7
		WHERE associate_id = $1 AND qualification = $2 AND version = $8`
)

func scanLicence(row scanner) (licence.StandingSnapshot, error) {
	var (
		s                      licence.StandingSnapshot
		from, until, revokedAt *time.Time
	)
	if err := row.Scan(&s.Associate, &s.Qualification, &from, &until, &s.Revoked, &revokedAt, &s.Version); err != nil {
		return s, err
	}
	if from != nil {
		s.ValidFrom = utc(*from)
	}
	s.ValidUntil, s.RevokedAt = utcOrNil(until), utcOrNil(revokedAt)
	return s, nil
}

func licenceArgs(s licence.StandingSnapshot) []any {
	return []any{s.Associate, s.Qualification, nilIfZero(s.ValidFrom), s.ValidUntil, s.Revoked, s.RevokedAt, s.Version}
}

// Save implements ports.LicenceRepo. The version is the producer's own: an insert over a key that has a row, and a
// replace whose stored version is not the expected one, are repository.ErrConcurrentUpdate.
func (r *LicenceRepo) Save(ctx context.Context, st *licence.Standing, expectedVersion int64) error {
	s := st.Snapshot()
	q := queryFor(ctx, r.pool)
	var rows int64
	if expectedVersion == 0 {
		tag, err := q.Exec(ctx, insertLicence, licenceArgs(s)...)
		if err != nil {
			return fmt.Errorf("insert licence %s of %s: %w", s.Qualification, s.Associate, err)
		}
		rows = tag.RowsAffected()
	} else {
		tag, err := q.Exec(ctx, updateLicence, append(licenceArgs(s), expectedVersion)...)
		if err != nil {
			return fmt.Errorf("update licence %s of %s: %w", s.Qualification, s.Associate, err)
		}
		rows = tag.RowsAffected()
	}
	if rows == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}

func (r *LicenceRepo) get(ctx context.Context, a shared.AssociateID, q shared.QualificationName, mode lockMode) (*licence.Standing, error) {
	what := fmt.Sprintf("licence %s of %s", q, a)
	if mode.locks() {
		if err := beforeLock(ctx, rankLicence); err != nil {
			return nil, err
		}
	}
	s, err := scanLicence(queryFor(ctx, r.pool).QueryRow(ctx, mode.pick(licenceByKey, licenceByKeyForShare, licenceByKeyForUpdate), a.String(), q.String()))
	if miss(err) {
		return nil, notFound(what)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	if mode.locks() {
		if err := afterLock(ctx, rankLicence, s.Associate+"/"+s.Qualification); err != nil {
			return nil, err
		}
	}
	st, err := licence.Restore(s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return st, nil
}

// Get implements ports.LicenceRepo.
func (r *LicenceRepo) Get(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	return r.get(ctx, a, q, lockNone)
}

// GetForShare implements ports.LicenceRepo. A key with no row has nothing to lock: a revoke that creates the row
// meanwhile is a tombstone, and the sign-on that read no row was refused as missing.
func (r *LicenceRepo) GetForShare(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	return r.get(ctx, a, q, lockShare)
}

// GetForUpdate implements ports.LicenceRepo.
func (r *LicenceRepo) GetForUpdate(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	return r.get(ctx, a, q, lockUpdate)
}
