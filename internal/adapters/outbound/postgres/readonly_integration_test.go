//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The MCP server reads through postgres.NewReadOnlyPool. A transaction pooler can refuse a default_transaction_read_only
// startup parameter, so the adapter itself begins every transaction on that pool READ ONLY, and a repository read outside a
// unit of work runs in a read-only transaction of its own instead of an autocommit statement. A write through any path
// fails with SQLSTATE 25006 and changes nothing (ADR 0014).

const readOnlySQLTransaction = "25006"

// readOnlyWorld is a seeded database with a read-write pool (the world's) and a read-only pool on the same database.
func readOnlyWorld(t *testing.T) (*world, *pgxpool.Pool) {
	t.Helper()
	w := newWorld(t)
	w.seed()
	ro, err := postgres.NewReadOnlyPool(context.Background(), w.pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeWithin(t, ro, 5*time.Second) })
	return w, ro
}

// closeWithin closes pool, failing instead of hanging when a connection is never handed back (Close waits for every
// acquired connection).
func closeWithin(t *testing.T, pool *pgxpool.Pool, d time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() { pool.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Errorf("closing the read-only pool hung for %s with %d connections acquired: a transaction never ended", d, pool.Stat().AcquiredConns())
	}
}

func assertReadOnlyRefusal(t *testing.T, what string, err error) {
	t.Helper()
	var pgErr interface{ SQLState() string } // *pgconn.PgError, named without importing the driver here
	if !errors.As(err, &pgErr) || pgErr.SQLState() != readOnlySQLTransaction {
		t.Errorf("%s through the read-only pool = %v, want SQLSTATE %s (read_only_sql_transaction)", what, err, readOnlySQLTransaction)
	}
}

// publicFingerprint is the md5 of every row of every public table: a count would miss an UPDATE.
func publicFingerprint(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY table_name`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(names) < 10 {
		t.Fatalf("public tables = %v (%v): the fingerprint would prove nothing", names, err)
	}
	var out []string
	for _, n := range names {
		var sum *string
		q := fmt.Sprintf(`SELECT md5(string_agg(x::text, ',' ORDER BY x::text)) FROM %s x`, n) //nolint:gosec // table names come from the catalogue
		if err := pool.QueryRow(ctx, q).Scan(&sum); err != nil {
			t.Fatal(err)
		}
		if sum == nil {
			s := "empty"
			sum = &s
		}
		out = append(out, n+"="+*sum)
	}
	return strings.Join(out, "\n")
}

func TestAWriteThroughTheReadOnlyPoolFailsWithSQLState25006AndChangesNothing(t *testing.T) {
	ctx := context.Background()
	w, ro := readOnlyWorld(t)
	before := publicFingerprint(t, w.pool)

	// Reads work, and an unknown row is a not-found, not a read-only refusal.
	reads := usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(ro), Units: postgres.NewUnitRepo(ro), Templates: postgres.NewTemplateRepo(ro),
		Inspections: postgres.NewInspectionRepo(ro), Policies: postgres.NewPolicyRepo(ro), Sessions: postgres.NewSessionRepo(ro),
		Licences: postgres.NewLicenceRepo(ro), Feed: postgres.NewLicenceFeed(ro), UoW: postgres.NewUnitOfWork(ro),
		Clock: w.clock, Ids: w.ids, Events: postgres.NewOutboxWriter(ro, events.Encoder{}),
	})
	if u, err := reads.GetUnit(ctx, siteWH1, "RT-02"); err != nil || u.Status != "IN_USE" {
		t.Fatalf("GetUnit through the read-only pool = %+v %v", u, err)
	}
	if _, err := reads.GetUnit(ctx, siteWH1, "RT-99"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("an unknown unit through the read-only pool = %v, want a not-found", err)
	}

	// Writes: outside a unit (queryFor), in a unit of work, and raw statements on the querier.
	assertReadOnlyRefusal(t, "LicenceFeed.RecordApplied outside a unit (queryFor Exec)", postgres.NewLicenceFeed(ro).RecordApplied(ctx, w.clock.Now()))
	_, err := postgres.NewProcessedEvents(ro).Claim(ctx, "evt-1", w.clock.Now())
	assertReadOnlyRefusal(t, "ProcessedEvents.Claim (queryFor Exec)", err)
	assertReadOnlyRefusal(t, "IdempotencyStore.Save", postgres.NewIdempotencyStore(ro).Save(ctx, repository.IdempotencyRecord{
		Key: "k-1", Fingerprint: "f", Status: 200, ContentType: "application/json", Body: []byte("{}"), CreatedAt: w.clock.Now()}))
	// 6 hours, not the default 8: a change that equals the default writes nothing, so it would not reach the pool.
	_, err = reads.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: "WH2", InspectionValidityHours: 6, SessionMaxHours: 12})
	assertReadOnlyRefusal(t, "a unit of work (ChangeSitePolicy)", err)
	_, err = reads.RegisterUnit(ctx, siteWH1, "RT-10", "reach-truck")
	assertReadOnlyRefusal(t, "a unit of work (RegisterUnit)", err)
	q := postgres.QuerierFor(ctx, ro)
	_, err = q.Exec(ctx, `DELETE FROM equipment_units`)
	assertReadOnlyRefusal(t, "a raw Exec", err)
	var n int
	assertReadOnlyRefusal(t, "a raw QueryRow", q.QueryRow(ctx, `UPDATE equipment_units SET version = version RETURNING 1`).Scan(&n))
	rows, err := q.Query(ctx, `DELETE FROM equipment_sessions RETURNING 1`)
	if err == nil {
		for rows.Next() {
		}
		rows.Close()
		err = rows.Err()
	}
	assertReadOnlyRefusal(t, "a raw Query", err)

	if after := publicFingerprint(t, w.pool); after != before {
		t.Fatalf("a table changed through the read-only pool:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// The read-write pool is untouched: cmd/api keeps NewPool.
	if _, err := w.svc.RegisterUnit(ctx, siteWH1, "RT-10", "reach-truck"); err != nil {
		t.Fatalf("the read-write pool refused a write: %v", err)
	}
}

// Every statement on the read-only pool runs inside a READ ONLY transaction, so transaction_read_only reads "on"
// whatever the session default says; the read-write pool's transactions read "off".
func TestTheReadOnlyPoolBeginsEveryTransactionReadOnly(t *testing.T) {
	ctx := context.Background()
	w, ro := readOnlyWorld(t)
	for _, c := range []struct {
		name string
		pool *pgxpool.Pool
		want string
	}{{"read-only", ro, "on"}, {"read-write", w.pool, "off"}} {
		var v string
		if err := postgres.QuerierFor(ctx, c.pool).QueryRow(ctx, `SHOW transaction_read_only`).Scan(&v); err != nil || v != c.want {
			t.Errorf("%s pool outside a unit: transaction_read_only = %q (%v), want %q", c.name, v, err, c.want)
		}
		err := postgres.NewUnitOfWork(c.pool).Do(ctx, func(ctx context.Context) error {
			return postgres.QuerierFor(ctx, c.pool).QueryRow(ctx, `SHOW transaction_read_only`).Scan(&v)
		})
		if err != nil || v != c.want {
			t.Errorf("%s pool in a unit: transaction_read_only = %q (%v), want %q", c.name, v, err, c.want)
		}
	}
}

// A list read on the read-only pool holds its transaction until the rows close; closing them must end it and hand the
// connection back, or the agent runs out of its MaxConns connections after that many reads. A statement that fails
// must hand it back too (pgx reports a failing statement on the rows, not from Query).
func TestReadsAndFailingStatementsOnTheReadOnlyPoolHandTheirConnectionsBack(t *testing.T) {
	ctx := context.Background()
	_, ro := readOnlyWorld(t)
	sessions, units := postgres.NewSessionRepo(ro), postgres.NewUnitRepo(ro)
	site, err := shared.NewSiteCode(siteWH1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3*postgres.MaxConns; i++ {
		if _, err := units.List(ctx, repository.UnitFilter{Site: site, Limit: 10}); err != nil {
			t.Fatalf("list %d: %v", i, err)
		}
		if _, err := sessions.List(ctx, repository.SessionFilter{Site: site, Limit: 10}); err != nil {
			t.Fatalf("session list %d: %v", i, err)
		}
		rows, err := postgres.QuerierFor(ctx, ro).Query(ctx, `SELECT no_such_column FROM equipment_units`)
		if err == nil {
			for rows.Next() {
			}
			rows.Close()
			err = rows.Err()
		}
		if err == nil {
			t.Fatalf("a bad statement %d succeeded", i)
		}
	}
	if got := ro.Stat().AcquiredConns(); got != 0 {
		t.Fatalf("%d connections are still acquired after the reads: a read-only transaction leaked", got)
	}
}
