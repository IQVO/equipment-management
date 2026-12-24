package usecases_test

import (
	"context"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// A unit in use goes out of service through its session: the session ends with UNIT_OUT_OF_SERVICE, the unit
// leaves service with the reason named, and the events are the end then the unit's change.
func TestTakingAUnitInUseOutOfServiceEndsItsSession(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	got, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR")
	f.must(err)
	if got.Status != "OUT_OF_SERVICE" || got.Version != 3 || got.OutOfService == nil || got.OutOfService.Reason != "REPAIR" || got.LastPassAt != nil {
		t.Fatalf("the unit = %+v", got)
	}
	s, err := f.svc.GetSession(ctx, id)
	f.must(err)
	if s.Status != "ENDED" || s.EndedReason != "UNIT_OUT_OF_SERVICE" || s.Version != 2 {
		t.Fatalf("the session = %+v", s)
	}
	sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged"})
	ev := f.store.Appended()[len(f.store.Appended())-2].(session.SignedOff)
	if ev.UnitStatus != equipment.StatusOutOfService {
		t.Fatalf("the sign-off says the unit is %s afterwards", ev.UnitStatus)
	}
	assertLockOrder(t, f.store)
}

// The defect report does the same with its own reason.
func TestReportingADefectEndsTheSessionAndTakesTheUnitOutOfService(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	got, err := f.svc.ReportDefect(ctx, site, "RT-01")
	f.must(err)
	if got.Status != "OUT_OF_SERVICE" || got.OutOfService == nil || got.OutOfService.Reason != "DEFECT_REPORTED" || got.Version != 3 {
		t.Fatalf("the unit = %+v", got)
	}
	if s, _ := f.svc.GetSession(ctx, id); s.Status != "ENDED" || s.EndedReason != "UNIT_OUT_OF_SERVICE" {
		t.Fatalf("the session = %+v", s)
	}
	sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged"})
	if _, err := f.signOnAs("RT-01", "A-2"); err == nil {
		t.Fatal("a unit with a defect was signed on to")
	}
	assertLockOrder(t, f.store)
}

// A defect is reported on a unit in use only; the unit is not in use otherwise, and a missing unit is not found.
func TestReportingADefectRefusals(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	ctx := context.Background()
	_, err := f.svc.ReportDefect(ctx, site, "RT-01")
	isErr(t, "available unit", err, equipment.ErrIllegalTransition)
	wantSlug(t, "available unit", err, "illegal-transition")
	_, err = f.svc.ReportDefect(ctx, site, "RT-99")
	wantSlug(t, "unknown unit", err, "not-found")
	_, err = f.svc.ReportDefect(ctx, " ", "RT-01")
	wantSlug(t, "malformed site", err, "invalid-unit")
	sameStrings(t, "events", f.events(), nil)
}

// Taking a unit out of service when it is not in use is what it was: no session, one event.
func TestTakingAnAvailableUnitOutOfServiceHasNoSessionToEnd(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	if _, err := f.svc.TakeUnitOutOfService(context.Background(), site, "RT-01", "DAMAGE"); err != nil {
		t.Fatal(err)
	}
	sameStrings(t, "events", f.events(), []string{"AvailabilityChanged"})
}

// A unit in use that has no session is stored data contradicting itself: a failure of the service, nothing changed,
// and no slug.
func TestAUnitInUseWithNoSessionIsAnInconsistencyNotARefusal(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	ctx := context.Background()
	f.must(f.store.Do(ctx, func(ctx context.Context) error {
		u, err := f.store.Units().GetByKey(ctx, site, "RT-01")
		if err != nil {
			return err
		}
		loaded := int64(u.Version())
		if err := u.SignOn(t0, false); err != nil {
			return err
		}
		return f.store.Units().Save(ctx, u, loaded)
	}))
	f.events()
	for name, call := range map[string]func() error{
		"take out of service": func() error { _, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR"); return err },
		"report a defect":     func() error { _, err := f.svc.ReportDefect(ctx, site, "RT-01"); return err },
	} {
		err := call()
		if err == nil {
			t.Fatalf("%s: a unit in use with no session was taken out of service", name)
		}
		if p, ok := usecases.Describe(err); ok {
			t.Fatalf("%s: the inconsistency has the slug %+v", name, p)
		}
	}
	if u, _ := f.svc.GetUnit(ctx, site, "RT-01"); u.Status != "IN_USE" || u.Version != 2 {
		t.Fatalf("the unit changed: %+v", u)
	}
	sameStrings(t, "events", f.events(), nil)
}
