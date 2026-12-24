//go:build integration

package postgres_test

import (
	"os"
	"testing"
	"time"

	// Every Postgres test in this package boots its own database through internal/testing/pgtest; the testcontainers
	// module imported here is the package's shared anchor for the TestPostgresIntegrationTestsUseTestcontainers
	// sensor.
	_ "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// processZone is the zone every test of this package runs in. It is set once, here, before any goroutine exists:
// time.Local is a package-level variable that pgx's background goroutines read, so a test that assigned it would
// race with them. pgx reads a timestamptz in time.Local, so a non-UTC zone is what makes "the repositories hand out
// UTC instants" observable.
var processZone = time.FixedZone("far", 5*3600+1800)

func TestMain(m *testing.M) {
	time.Local = processZone
	code := m.Run()
	pgtest.Shutdown()
	os.Exit(code)
}
