package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LicenceFeed is the pgx-backed ports.LicenceFeed: one row, written by the first applied licence event and moved
// forward after. No row means the feed never delivered.
type LicenceFeed struct{ pool *pgxpool.Pool }

// NewLicenceFeed constructs a LicenceFeed over pool.
func NewLicenceFeed(pool *pgxpool.Pool) *LicenceFeed { return &LicenceFeed{pool: pool} }

const (
	feedLastApplied = `SELECT last_applied_at FROM licence_feed_state WHERE id = 1`
	// The update runs only when the instant is later, so an earlier one leaves the row, and its lock, alone.
	recordFeedApplied = `INSERT INTO licence_feed_state (id, last_applied_at) VALUES (1, $1)
		ON CONFLICT (id) DO UPDATE SET last_applied_at = EXCLUDED.last_applied_at
		WHERE licence_feed_state.last_applied_at < EXCLUDED.last_applied_at`
)

// LastAppliedAt implements ports.LicenceFeed.
func (f *LicenceFeed) LastAppliedAt(ctx context.Context) (time.Time, bool, error) {
	var at time.Time
	err := queryFor(ctx, f.pool).QueryRow(ctx, feedLastApplied).Scan(&at)
	if miss(err) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read the licence feed: %w", err)
	}
	return utc(at), true, nil
}

// RecordApplied implements ports.LicenceFeed. It only moves forward.
func (f *LicenceFeed) RecordApplied(ctx context.Context, at time.Time) error {
	if _, err := queryFor(ctx, f.pool).Exec(ctx, recordFeedApplied, at); err != nil {
		return fmt.Errorf("record the licence feed: %w", err)
	}
	return nil
}
