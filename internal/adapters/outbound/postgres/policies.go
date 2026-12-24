package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// PolicyRepo is the pgx-backed ports.PolicyRepo. A site that stored no policy has no row.
type PolicyRepo struct{ pool *pgxpool.Pool }

// NewPolicyRepo constructs a PolicyRepo over pool.
func NewPolicyRepo(pool *pgxpool.Pool) *PolicyRepo { return &PolicyRepo{pool: pool} }

const (
	policyColumns = `site, licence_check, pre_use_gate, inspection_validity_hours, session_max_hours, version`

	policyBySite = `SELECT ` + policyColumns + ` FROM site_policies WHERE site = $1`
	insertPolicy = `INSERT INTO site_policies (` + policyColumns + `) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`
	updatePolicy = `UPDATE site_policies SET licence_check = $2, pre_use_gate = $3, inspection_validity_hours = $4,
		session_max_hours = $5, version = $6 WHERE site = $1 AND version = $7`
)

func policyArgs(s policy.Snapshot) []any {
	return []any{s.Site, s.LicenceCheck, s.PreUseGate, s.InspectionValidityHours, s.SessionMaxHours, s.Version}
}

// Get implements ports.PolicyRepo.
func (r *PolicyRepo) Get(ctx context.Context, site shared.SiteCode) (*policy.Policy, error) {
	var s policy.Snapshot
	err := queryFor(ctx, r.pool).QueryRow(ctx, policyBySite, site.String()).
		Scan(&s.Site, &s.LicenceCheck, &s.PreUseGate, &s.InspectionValidityHours, &s.SessionMaxHours, &s.Version)
	if miss(err) {
		return nil, notFound("policy of " + site.String())
	}
	if err != nil {
		return nil, fmt.Errorf("read policy of %s: %w", site, err)
	}
	p, err := policy.Restore(s)
	if err != nil {
		return nil, fmt.Errorf("policy of %s: %w", site, err)
	}
	return p, nil
}

// Save implements ports.PolicyRepo: an insert over a stored policy, and an update whose stored version is not the
// expected one, are repository.ErrConcurrentUpdate.
func (r *PolicyRepo) Save(ctx context.Context, p *policy.Policy, expectedVersion int64) error {
	s := p.Snapshot()
	q := queryFor(ctx, r.pool)
	var rows int64
	if expectedVersion == 0 {
		tag, err := q.Exec(ctx, insertPolicy, policyArgs(s)...)
		if err != nil {
			return fmt.Errorf("insert policy of %s: %w", s.Site, err)
		}
		rows = tag.RowsAffected()
	} else {
		tag, err := q.Exec(ctx, updatePolicy, append(policyArgs(s), expectedVersion)...)
		if err != nil {
			return fmt.Errorf("update policy of %s: %w", s.Site, err)
		}
		rows = tag.RowsAffected()
	}
	if rows == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}
