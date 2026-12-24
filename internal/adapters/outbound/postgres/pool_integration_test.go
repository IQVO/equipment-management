//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// The pool holds the connections ADR 0008 states and every connection carries the statement timeout.
func TestThePoolCarriesTheDocumentedLimits(t *testing.T) {
	pool := newLeakSafePool(t)
	if postgres.MaxConns != documentedMaxConns {
		t.Fatalf("MaxConns = %d, want %d", postgres.MaxConns, documentedMaxConns)
	}
	var got string
	if err := pool.QueryRow(context.Background(), `SHOW statement_timeout`).Scan(&got); err != nil || got != postgres.StatementTimeout {
		t.Fatalf("statement_timeout = %q, %v; want %q", got, err, postgres.StatementTimeout)
	}
}

// A statement that waits for longer than the timeout is cancelled by the server (SQLSTATE 57014) and the caller gets
// an error instead of a connection pinned for good; the REST change maps it to a retryable answer.
func TestAStatementThatOutlastsTheTimeoutIsCancelled(t *testing.T) {
	pool := newLeakSafePool(t)
	start := time.Now()
	_, err := pool.Exec(context.Background(), `SELECT pg_sleep(60)`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Fatalf("error = %v, want SQLSTATE 57014 (query canceled)", err)
	}
	if took := time.Since(start); took < 9*time.Second || took > 20*time.Second {
		t.Fatalf("the statement was cancelled after %v, want about %s", took, postgres.StatementTimeout)
	}
}

// A request that is cancelled in the middle of a unit of work still rolls it back: the rollback runs on a context of
// its own.
func TestACancelledRequestStillRollsItsUnitOfWorkBack(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := watched(t, w.pool).Do(ctx, func(ctx context.Context) error {
		if err := w.sink.Append(ctx, ev("Cancelled")); err != nil {
			return err
		}
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Do = %v, want the cancellation", err)
	}
	if got := w.sink.names(t); len(got) != 0 {
		t.Fatalf("a cancelled unit of work kept %v", got)
	}
}

// A database that is gone is an error from Do, not a hang or a panic.
func TestAUnitOfWorkOnAMissingDatabaseFails(t *testing.T) {
	dsn := pgtest.URL(t)
	pool, err := postgres.NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	pgtest.Drop(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := postgres.NewUnitOfWork(pool).Do(ctx, func(context.Context) error { return nil }); err == nil {
		t.Fatal("a unit of work on a dropped database succeeded")
	}
}
