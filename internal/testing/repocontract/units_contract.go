package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// RunUnitRepoContract runs the contract of ports.UnitRepo.
func RunUnitRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"units-miss-is-not-found": unitMiss, "units-round-trip": unitRoundTrip, "units-same-id-twice": unitSameIDTwice,
		"units-natural-key-is-unique-and-case-sensitive": unitNaturalKey, "units-version-guard": unitVersionGuard,
		"units-any-of-type": unitAnyOfType, "units-list-order-and-paging": unitListPaging, "units-list-filters": unitListFilters,
		"units-list-invalid-filter": unitListInvalid,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func unitMiss(t *testing.T, e Env) {
	ctx := context.Background()
	for name, get := range map[string]func() (*equipment.Unit, error){
		"Get":               func() (*equipment.Unit, error) { return e.Units.Get(ctx, unitID(1)) },
		"GetForUpdate":      func() (*equipment.Unit, error) { return e.Units.GetForUpdate(ctx, unitID(1)) },
		"GetByKey":          func() (*equipment.Unit, error) { return e.Units.GetByKey(ctx, site, "RT-01") },
		"GetByKeyForUpdate": func() (*equipment.Unit, error) { return e.Units.GetByKeyForUpdate(ctx, site, "RT-01") },
	} {
		if _, err := get(); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("%s of a missing unit = %v, want ErrNotFound", name, err)
		}
	}
}

// sameUnit compares what a unit stores, comparing instants as instants: an adapter keeps the instant, not the
// zone it was written in.
func sameUnit(a, b equipment.UnitSnapshot) bool {
	a.OutOfServiceSince, b.OutOfServiceSince = a.OutOfServiceSince.UTC(), b.OutOfServiceSince.UTC()
	if (a.LastPassAt == nil) != (b.LastPassAt == nil) || (a.LastPassAt != nil && !a.LastPassAt.Equal(*b.LastPassAt)) {
		return false
	}
	a.LastPassAt, b.LastPassAt = nil, nil
	return reflect.DeepEqual(a, b)
}

// A unit comes back equal through every getter in every state it can store: with no pass, with a pass given in a
// zone with an offset, and out of service.
func unitRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	zone := time.FixedZone("BRT", -3*3600)
	plain := unit(t, 1, site, "RT-01", truck(t, "reach-truck"))
	passed := unit(t, 2, site, "RT-02", truck(t, "reach-truck"))
	must(t, passed.RecordPass(time.Date(2026, 12, 22, 9, 30, 15, 123456000, zone)))
	broken := unit(t, 3, site, "RT-03", truck(t, "reach-truck"))
	must(t, broken.TakeOutOfService(time.Date(2026, 12, 22, 10, 0, 0, 0, zone), equipment.ReasonRepair))
	for _, u := range []*equipment.Unit{plain, passed, broken} {
		must(t, e.Units.Save(ctx, u, 0))
		byID, err := e.Units.Get(ctx, u.ID())
		if err != nil || !sameUnit(byID.Snapshot(), u.Snapshot()) {
			t.Fatalf("Get(%s) = %+v, %v; want %+v", u.ID(), byID, err, u.Snapshot())
		}
		byKey, err := e.Units.GetByKeyForUpdate(ctx, u.Site(), u.Code())
		if err != nil || !sameUnit(byKey.Snapshot(), u.Snapshot()) || byKey.PullEvents() != nil {
			t.Fatalf("GetByKeyForUpdate(%s) = %+v, %v; want %+v with no pending events", u.Code(), byKey, err, u.Snapshot())
		}
	}
}

func unitSameIDTwice(t *testing.T, e Env) {
	ctx := context.Background()
	ty := aid(t, "cart")
	must(t, e.Units.Save(ctx, unit(t, 1, site, "C-01", ty), 0))
	if err := e.Units.Save(ctx, unit(t, 1, site, "C-02", ty), 0); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("a second insert of the id = %v, want ErrConcurrentUpdate", err)
	}
	if _, err := e.Units.GetByKey(ctx, site, "C-02"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a refused insert left a unit under the new key: %v", err)
	}
}

// The natural key (site, code) is held by one unit for ever: another id with the key is refused, the same code at
// another site is another unit, and codes differing in case are different codes.
func unitNaturalKey(t *testing.T, e Env) {
	ctx := context.Background()
	ty := aid(t, "cart")
	must(t, e.Units.Save(ctx, unit(t, 1, site, "RT-01", ty), 0))
	if err := e.Units.Save(ctx, unit(t, 2, site, "RT-01", ty), 0); !errors.Is(err, repository.ErrUnitAlreadyRegistered) {
		t.Fatalf("a second unit with the key = %v, want ErrUnitAlreadyRegistered", err)
	}
	must(t, e.Units.Save(ctx, unit(t, 3, "WH2", "RT-01", ty), 0))
	must(t, e.Units.Save(ctx, unit(t, 4, site, "rt-01", ty), 0))
	for key, want := range map[[2]string]shared.UnitID{{"WH1", "RT-01"}: unitID(1), {"WH2", "RT-01"}: unitID(3), {"WH1", "rt-01"}: unitID(4)} {
		got, err := e.Units.GetByKey(ctx, shared.SiteCode(key[0]), shared.UnitCode(key[1]))
		if err != nil || got.ID() != want {
			t.Fatalf("GetByKey(%v) = %v, %v; want unit %s", key, got, err, want)
		}
	}
}

func unitVersionGuard(t *testing.T, e Env) {
	ctx := context.Background()
	u := unit(t, 1, site, "RT-01", truck(t, "reach-truck"))
	must(t, e.Units.Save(ctx, u, 0))
	must(t, u.RecordFail(created))
	if err := e.Units.Save(ctx, u, 7); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("Save over a stale version = %v, want ErrConcurrentUpdate", err)
	}
	if got, _ := e.Units.Get(ctx, u.ID()); got.Version() != 1 || got.Status() != equipment.StatusAvailable {
		t.Fatalf("a refused save changed the unit: %+v", got.Snapshot())
	}
	must(t, e.Units.Save(ctx, u, 1))
	got, _ := e.Units.Get(ctx, u.ID())
	if oos, in := got.OutOfService(); got.Version() != 2 || !in || oos.Reason != equipment.ReasonFailedInspection {
		t.Fatalf("the update is not stored: %+v", got.Snapshot())
	}
	if err := e.Units.Save(ctx, unit(t, 9, site, "RT-09", aid(t, "cart")), 3); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an update of a unit that does not exist = %v, want ErrConcurrentUpdate", err)
	}
}

func unitAnyOfType(t *testing.T, e Env) {
	ctx := context.Background()
	if got, err := e.Units.AnyOfType(ctx, "cart"); err != nil || got {
		t.Fatalf("AnyOfType on an empty store = %v, %v", got, err)
	}
	must(t, e.Units.Save(ctx, unit(t, 1, "WH2", "C-01", aid(t, "cart")), 0))
	for code, want := range map[shared.TypeCode]bool{"cart": true, "reach-truck": false} {
		if got, err := e.Units.AnyOfType(ctx, code); err != nil || got != want {
			t.Fatalf("AnyOfType(%s) = %v, %v; want %v", code, got, err, want)
		}
	}
}
