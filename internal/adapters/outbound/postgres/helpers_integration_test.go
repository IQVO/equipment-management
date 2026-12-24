//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres/pgtx"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// connect opens one plain connection on the database at dsn, closed when the test ends.
func connect(t *testing.T, dsn string) (*pgx.Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(ctx)) })
	return conn, ctx
}

// documentedMaxConns is the pool size ADR 0008 states. The concurrency tests run writers in parallel and need it: a
// pool of one would turn every second connection into a wait.
const documentedMaxConns = 10

// newLeakSafePool returns a pool on a fresh database. The pool is closed when the test passes and left alone when it
// fails: pgxpool.Close waits for every connection to come back, so a leaking unit of work (a transaction nobody
// ended) would turn a failed assertion into a hang until the test binary times out. The databases of a failed run
// die with the container.
func newLeakSafePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return newLeakSafePoolWith(t, func(_ *testing.T, dsn string) string { return dsn })
}

// newLeakSafePoolWith is newLeakSafePool on a DSN the caller adjusts, for a session setting say.
func newLeakSafePoolWith(t *testing.T, adjust func(*testing.T, string) string) *pgxpool.Pool {
	t.Helper()
	pool, err := postgres.NewPool(context.Background(), adjust(t, pgtest.URL(t)))
	if err != nil {
		t.Fatal(err)
	}
	if got := pool.Config().MaxConns; got != documentedMaxConns {
		t.Fatalf("the pool holds at most %d connections, ADR 0008 says %d", got, documentedMaxConns)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			pool.Close()
		}
	})
	return pool
}

// watchedUnitOfWork wraps the real unit of work and, when a top-level unit returns (normally, with an error or by
// panic), checks that the transaction it opened has ended: a transaction left open holds its row locks and its
// pooled connection, and would otherwise show up only as a wedge of the tests that come after it. A leaked
// transaction is rolled back here so the pool stays usable.
type watchedUnitOfWork struct {
	t     *testing.T
	inner ports.UnitOfWork
}

func watched(t *testing.T, pool *pgxpool.Pool) watchedUnitOfWork {
	return watchedUnitOfWork{t: t, inner: postgres.NewUnitOfWork(pool)}
}

func (w watchedUnitOfWork) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, nested := pgtx.From(ctx); nested {
		return w.inner.Do(ctx, fn)
	}
	var tx pgx.Tx
	defer func() { w.assertEnded(tx) }()
	return w.inner.Do(ctx, func(ctx context.Context) error {
		tx, _ = pgtx.From(ctx)
		return fn(ctx)
	})
}

// assertEnded fails the test when the transaction still answers: a finished one refuses every statement with
// pgx.ErrTxClosed.
func (w watchedUnitOfWork) assertEnded(tx pgx.Tx) {
	w.t.Helper()
	if tx == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := tx.Exec(ctx, `SELECT 1`); errors.Is(err, pgx.ErrTxClosed) {
		return
	}
	w.t.Errorf("the unit of work returned and left its transaction open")
	_ = tx.Rollback(ctx)
}
