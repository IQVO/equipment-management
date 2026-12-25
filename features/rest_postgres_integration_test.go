//go:build integration

package features_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/jackc/pgx/v5/pgxpool"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/application/housekeeping"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// shiftedClock is the system clock moved forward by what a scenario asked for: the database stores the instants the
// use cases hand it, so a scenario can age a session or an inspection without waiting.
type shiftedClock struct {
	mu     sync.Mutex
	offset time.Duration
	base   system.Clock
}

func (c *shiftedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.base.Now().Add(c.offset)
}

func (c *shiftedClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += d
}

// postgresApp is the router wired the way cmd/api wires it, over a database of its own, with a clock a scenario moves.
func postgresApp(t *testing.T) restApp {
	t.Helper()
	pool := pgtest.NewPool(t)
	uow := postgres.NewUnitOfWork(pool)
	clock := &shiftedClock{}
	svc := usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: uow,
		Clock: clock, Ids: system.NewIDGenerator(), Events: postgres.NewOutboxWriter(pool, events.Encoder{}),
	})
	return restApp{
		handler: inboundhttp.NewRouter(&inboundhttp.Server{Service: svc, Idempotency: postgres.NewIdempotencyStore(pool), UoW: uow, Now: clock.Now}),
		advance: clock.advance,
		sweep:   housekeeping.NewSessionSweeper(svc, nil).Pass,
		// What the real writer put in the outbox table, in the order it did.
		published: func() ([]publishedEvent, error) { return outboxRows(pool) },
	}
}

// TestRESTFeaturesOverPostgres runs the REST features against a real Postgres: the same scenarios, the same
// answers, with the repositories, the unit of work, the idempotency store and the outbox writer of the production wiring.
func TestRESTFeaturesOverPostgres(t *testing.T) {
	currentT = t
	previous := restBackend
	restBackend = postgresApp
	t.Cleanup(func() { restBackend = previous })
	suite := godog.TestSuite{
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			r := newRestWorld()
			sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
				*r = *newRestWorld()
				return ctx, nil
			})
			registerRestSteps(sc, r)
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"rest_surface.feature", "rest_inspections_sessions.feature", "events.feature"}, Strict: true, TestingT: t},
	}
	if suite.Run() != 0 {
		t.Fatal("non-zero status returned, failed to run the REST features over Postgres")
	}
}

// outboxRows reads the messages the outbox writer stored, in the order of their ids.
func outboxRows(pool *pgxpool.Pool) ([]publishedEvent, error) {
	rows, err := pool.Query(context.Background(), `SELECT event_type, convert_from(key, 'UTF8'), value FROM outbox_events ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []publishedEvent
	for rows.Next() {
		var typ, key string
		var value []byte
		if err := rows.Scan(&typ, &key, &value); err != nil {
			return nil, err
		}
		p, err := publishedOf(typ, key, value)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
