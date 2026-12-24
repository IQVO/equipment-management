//go:build integration

package postgres_test

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/testing/repocontract"
)

// envOn wires every repository of the adapter over the pool, with the recording sink as the event sink.
func envOn(t *testing.T, pool *pgxpool.Pool) repocontract.Env {
	t.Helper()
	sink := newRecordingSink(t, pool)
	return repocontract.Env{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), Processed: postgres.NewProcessedEvents(pool), Idempotency: postgres.NewIdempotencyStore(pool),
		UoW: watched(t, pool), Events: sink, Recorded: sink.names,
	}
}

// The behavioural contract the in-memory twin passes, run against a real Postgres: every case gets its own database
// cloned from the migrated template, so the concurrency cases run on real transactions and row locks.
func TestPostgresSatisfiesTheRepositoryContract(t *testing.T) {
	repocontract.Run(t, func(t *testing.T) repocontract.Env { return envOn(t, newLeakSafePool(t)) })
}

// The same contract on connections whose session settings differ from the defaults: a time zone far from UTC and a
// date style that reads 01/02/2026 as the first of February. The adapter sets nothing on the session and binds
// every instant as a typed parameter, so nothing may change.
func TestPostgresSatisfiesTheRepositoryContractUnderOtherSessionSettings(t *testing.T) {
	repocontract.Run(t, func(t *testing.T) repocontract.Env {
		pool := newLeakSafePoolWith(t, func(t *testing.T, dsn string) string {
			u, err := url.Parse(dsn)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			q.Set("timezone", "Asia/Tokyo")
			q.Set("datestyle", "SQL,DMY")
			u.RawQuery = q.Encode()
			return u.String()
		})
		return envOn(t, pool)
	})
}
