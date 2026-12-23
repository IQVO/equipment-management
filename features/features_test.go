// Package features_test hosts the godog (Cucumber for Go) acceptance suite next to the .feature files it runs
// (no Go file lives at the repo root). It drives the real domain: the REST layer and the persistence it will
// run over do not exist yet, so every step calls the aggregates directly.
package features_test

import (
	"context"
	"testing"

	"github.com/cucumber/godog"
)

// TestFeatures runs every Gherkin feature in this directory.
func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		ScenarioInitializer: InitializeScenario,
		Options:             &godog.Options{Format: "pretty", Paths: []string{"."}, Strict: true, TestingT: t},
	}
	if suite.Run() != 0 {
		t.Fatal("non-zero status returned, failed to run feature tests")
	}
}

// InitializeScenario registers every step over a fresh world per scenario.
func InitializeScenario(sc *godog.ScenarioContext) {
	w := &world{}
	iw := newInspectionWorld()
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*w = *newWorld()
		*iw = *newInspectionWorld()
		return ctx, nil
	})
	registerTypeSteps(sc, w)
	registerUnitSteps(sc, w)
	registerOutcomeSteps(sc, w)
	registerInspectionSteps(sc, iw)
}
