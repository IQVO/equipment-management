//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/shared"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// A version the integer column cannot hold names no published checklist: the lookup answers "not found", never the
// driver's out-of-range error (a caller can send any number as the version a type pins).
func TestATemplateVersionBeyondTheColumnIsNotFoundNotADriverError(t *testing.T) {
	repo := postgres.NewTemplateRepo(pgtest.NewPool(t))
	id, err := shared.NewTemplateID("pre-use")
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{math.MaxInt32 + 1, 13126024333, math.MaxInt64, 0, -1} {
		if _, err := repo.Get(context.Background(), id, version); !errors.Is(err, ports.ErrNotFound) {
			t.Errorf("Get(version %d) = %v, want ports.ErrNotFound", version, err)
		}
	}
}
