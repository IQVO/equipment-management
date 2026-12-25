// Package postgres provides the pgx-backed implementations of the outbound ports (the type, unit, checklist
// template, inspection, site policy, session, licence, licence feed and processed-event repositories and the unit of
// work) plus a golang-migrate runner over the SQL migrations embedded in the top-level migrations package, so the
// binary needs no migrations directory on disk. ADR 0008 states the schema, the version guard, the unit of work and
// the order in which the repositories take row locks.
package postgres

import (
	"context"
	"fmt"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres/pgtrace"
)

// MaxConns is this adapter's per-process connection ceiling, the fleet's usual five doubled: a sign-on, a sign-off
// and the sweep hold a connection for the length of their unit of work while they wait for a row lock.
const MaxConns = 10

// StatementTimeout bounds how long one statement may run, and so how long it may wait for a row lock. A lock wait
// that long means a unit of work held a row far longer than a command ever should; the statement fails and the
// caller maps that to a retryable error.
const StatementTimeout = "10s"

// NewPool opens a connection pool against databaseURL with MaxConns and StatementTimeout applied to every
// connection. It sets no time zone: nothing this adapter reads or writes depends on the session's.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	config.MaxConns = MaxConns
	config.ConnConfig.Tracer = pgtrace.NewTracer()
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET statement_timeout = '"+StatementTimeout+"'")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := otelpgx.RecordStats(pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pool stats: %w", err)
	}
	return pool, nil
}
