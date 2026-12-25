//go:build integration

package main

import (
	"os"
	"testing"

	// Every Postgres-touching integration test of this package boots its database through internal/testing/pgtest: the
	// testcontainers module imported here is the package's anchor for the sensor that every such test uses it.
	_ "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/claudioed/equipment-management/internal/testing/kafkatest"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

func TestMain(m *testing.M) {
	code := m.Run()
	pgtest.Shutdown()
	kafkatest.Shutdown()
	os.Exit(code)
}
