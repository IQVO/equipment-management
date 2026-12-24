package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ProcessedEvents is the pgx-backed ports.ProcessedEvents.
type ProcessedEvents struct{ pool *pgxpool.Pool }

// NewProcessedEvents constructs a ProcessedEvents over pool.
func NewProcessedEvents(pool *pgxpool.Pool) *ProcessedEvents { return &ProcessedEvents{pool: pool} }

// The insert is the claim: a second claimant of an id waits for the first to commit and then inserts nothing, or
// inserts when the first rolled back.
const claimEvent = `INSERT INTO processed_events (event_id, processed_at) VALUES ($1, $2) ON CONFLICT DO NOTHING`

// Claim implements ports.ProcessedEvents.
func (p *ProcessedEvents) Claim(ctx context.Context, eventID string, at time.Time) (bool, error) {
	tag, err := queryFor(ctx, p.pool).Exec(ctx, claimEvent, eventID, at)
	if err != nil {
		return false, fmt.Errorf("claim event %s: %w", eventID, err)
	}
	return tag.RowsAffected() == 1, nil
}
