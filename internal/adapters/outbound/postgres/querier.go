package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres/pgtx"
	"github.com/claudioed/equipment-management/internal/application/ports"
)

// querier is the part of pgx that *pgxpool.Pool and pgx.Tx share and the repositories need, so one SQL text runs
// against either.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// queryFor returns the transaction carried by ctx, or the pool when there is none: a repository used outside a
// unit of work runs each statement on its own (in a READ ONLY transaction of its own on a NewReadOnlyPool pool).
func queryFor(ctx context.Context, pool *pgxpool.Pool) querier {
	if tx, ok := pgtx.From(ctx); ok {
		return tx
	}
	if isReadOnly(pool) {
		return readOnlyQuerier{pool: pool}
	}
	return pool
}

// uniqueViolation is the SQLSTATE of a primary key or UNIQUE constraint refusing a row.
const uniqueViolation = "23505"

// violatedConstraint returns the name of the unique constraint err reports, or "" when err is not a unique
// violation.
func violatedConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return pgErr.ConstraintName
	}
	return ""
}

// miss reports whether err is the empty result of a QueryRow.
func miss(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// notFound wraps ports.ErrNotFound with what was asked for.
func notFound(what string) error { return fmt.Errorf("%w: %s", ports.ErrNotFound, what) }

// utc returns the instant in UTC: pgx hands a timestamptz out in the process's zone, and the domain compares and
// prints instants, not zones.
func utc(t time.Time) time.Time { return t.UTC() }

// utcOrNil returns the instant of a nullable timestamptz in UTC, or nil.
func utcOrNil(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

// nilIfZero is the value to bind for an optional instant: nil (NULL) when the domain holds the zero time.
func nilIfZero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// scanner is what a pgx.Row and a pgx.Rows share: one row's worth of Scan.
type scanner interface {
	Scan(dest ...any) error
}

// lockMode is how a locking read holds the row it reads.
type lockMode int

const (
	// lockNone is a plain read: no row lock.
	lockNone lockMode = iota
	// lockShare holds the row for share: another share lock may coexist, an update lock waits.
	lockShare
	// lockUpdate holds the row for update until the unit of work ends.
	lockUpdate
)

// pick returns the statement of the mode out of the three variants of one read.
func (m lockMode) pick(plain, share, update string) string {
	switch m {
	case lockShare:
		return share
	case lockUpdate:
		return update
	}
	return plain
}

// locks reports whether the mode takes a row lock.
func (m lockMode) locks() bool { return m != lockNone }

// collect scans every row of rows with scan and closes rows.
func collect[T any](rows pgx.Rows, scan func(scanner) (T, error)) ([]T, error) {
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
