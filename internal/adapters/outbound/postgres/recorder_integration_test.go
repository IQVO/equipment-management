//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres/pgtx"
	"github.com/claudioed/equipment-management/internal/application/ports"
)

// recordingSink is an event sink that writes in the unit of work's transaction, so the contract can see that events
// commit and roll back with the rows. The outbox table and the encoding belong to a later change; the table here
// is created by the test, in the test's own database, and is not part of the schema.
type recordingSink struct{ pool *pgxpool.Pool }

var _ ports.EventSink = (*recordingSink)(nil)

func newRecordingSink(t *testing.T, pool *pgxpool.Pool) *recordingSink {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `CREATE TABLE recorded_events (id bigserial PRIMARY KEY, name text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return &recordingSink{pool: pool}
}

func (s *recordingSink) Append(ctx context.Context, evs ...ports.Event) error {
	for _, ev := range evs {
		var err error
		if tx, ok := pgtx.From(ctx); ok {
			_, err = tx.Exec(ctx, `INSERT INTO recorded_events (name) VALUES ($1)`, ev.EventName())
		} else {
			_, err = s.pool.Exec(ctx, `INSERT INTO recorded_events (name) VALUES ($1)`, ev.EventName())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// names returns the names of the events committed so far, in the order they were appended.
func (s *recordingSink) names(t *testing.T) []string {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT name FROM recorded_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
