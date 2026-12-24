//go:build integration

package features_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/cucumber/godog"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// discardEvents accepts the events a command raises: the outbox is a later change, as in cmd/api.
type discardEvents struct{}

func (discardEvents) Append(context.Context, ...ports.Event) error { return nil }

// postgresHandler is the router wired the way cmd/api wires it, over a database of its own.
func postgresHandler(t *testing.T) http.Handler {
	t.Helper()
	pool := pgtest.NewPool(t)
	uow := postgres.NewUnitOfWork(pool)
	svc := usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: uow,
		Clock: system.Clock{}, Ids: system.NewIDGenerator(), Events: discardEvents{},
	})
	return inboundhttp.NewRouter(&inboundhttp.Server{Service: svc, Idempotency: postgres.NewIdempotencyStore(pool), UoW: uow})
}

// TestRESTFeaturesOverPostgres runs rest_surface.feature against a real Postgres: the same scenarios, the same
// answers, with the repositories, the unit of work and the idempotency store of the production wiring.
func TestRESTFeaturesOverPostgres(t *testing.T) {
	currentT = t
	previous := restBackend
	restBackend = postgresHandler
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
		Options: &godog.Options{Format: "pretty", Paths: []string{"rest_surface.feature"}, Strict: true, TestingT: t},
	}
	if suite.Run() != 0 {
		t.Fatal("non-zero status returned, failed to run the REST features over Postgres")
	}
}
