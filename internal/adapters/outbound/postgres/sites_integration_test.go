//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The sites with an active session come back once each in bytewise order (digits, then upper case, then lower case,
// as the twin sorts Go strings), however many sites there are and whatever order the rows were written in: the
// statement orders its result, it does not rely on the plan happening to.
func TestTheSitesWithAnActiveSessionAreSortedBytewise(t *testing.T) {
	pool := newLeakSafePool(t)
	ctx := context.Background()
	var want []shared.SiteCode
	names := []string{"0-dock", "B-main", "Z-annex", "a-yard", "m-hub", "~spare"}
	for i := 80; i >= 1; i-- {
		names = append(names, fmt.Sprintf("S%03d", i))
	}
	for i, site := range names {
		for n := range 3 {
			status, ended, reason := "ACTIVE", "NULL", "''"
			if n == 2 {
				status, ended, reason = "ENDED", "now()", "'OPERATOR'"
			}
			_, err := pool.Exec(ctx, fmt.Sprintf(`INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, ended_at, ended_reason, version)
				VALUES ('s%d-%d', 'u%d-%d', $1, 'C', 'cart', 'a%d-%d', '{}', '%s', now() - interval '1 hour', %s, %s, 1)`, i, n, i, n, i, n, status, ended, reason), site)
			if err != nil {
				t.Fatal(err)
			}
		}
		want = append(want, shared.SiteCode(site))
	}
	slices.Sort(want)
	got, err := postgres.NewSessionRepo(pool).ActiveSites(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ActiveSites = %v, want %v", got, want)
	}
}

// A unit saved over the natural key of another unit is refused with the key's own error, not a database error. The
// domain never changes a unit's key, so the case is built from a restored snapshot.
func TestAnUpdateOntoTheKeyOfAnotherUnitIsRefusedAsAnAlreadyRegisteredKey(t *testing.T) {
	w := newWorld(t)
	w.seed()
	ctx := context.Background()
	units := postgres.NewUnitRepo(w.pool)
	u, err := units.GetByKey(ctx, siteWH1, "CT-01")
	w.must(err)
	snap := u.Snapshot()
	snap.Code = "CT-03"
	moved, err := equipment.RestoreUnit(snap)
	w.must(err)
	if err := units.Save(ctx, moved, int64(u.Version())); err != repository.ErrUnitAlreadyRegistered {
		t.Fatalf("Save = %v, want ErrUnitAlreadyRegistered", err)
	}
	snap.Code = "CT-99"
	free, err := equipment.RestoreUnit(snap)
	w.must(err)
	if err := units.Save(ctx, free, int64(u.Version())); err != nil {
		t.Fatalf("Save onto a free key = %v", err)
	}
	if got, err := units.GetByKey(ctx, siteWH1, "CT-99"); err != nil || got.ID() != u.ID() {
		t.Fatalf("the unit under its new key = %v, %v", got, err)
	}
}
