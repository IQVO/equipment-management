package usecases_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// With no policy a site has the pre-use gate off: a truck is available at once. This is the legacy case: nothing
// about inspections changes what a site that set nothing sees.
func TestRegisterUnitWithNoPolicyIsAvailable(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.events()
	u := f.register("RT-01", "reach-truck")
	if u.Status != "AVAILABLE" || u.Version != 1 || u.ID != memory.SeqUnitID(1).String() || u.Site != site || u.Code != "RT-01" || u.TypeCode != "reach-truck" {
		t.Fatalf("view = %+v", u)
	}
	if u.OutOfService != nil || u.LastPassAt != nil || u.InspectionValidUntil != nil {
		t.Fatalf("a new unit has an out-of-service record or a pass: %+v", u)
	}
	sameStrings(t, "events", f.events(), []string{"UnitRegistered"})
}

func TestRegisterUnitStatusFollowsTheTypeAndTheSitesGate(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	_, err := f.svc.DefineType(context.Background(), cartInput())
	f.must(err)
	f.policy(site, true, 8)
	if u := f.register("RT-01", "reach-truck"); u.Status != "AWAITING_INSPECTION" {
		t.Fatalf("truck at a gated site = %s", u.Status)
	}
	if u := f.register("C-01", "picking-cart"); u.Status != "AVAILABLE" {
		t.Fatalf("cart at a gated site = %s", u.Status)
	}
	u, err := f.svc.RegisterUnit(context.Background(), "WH2", "RT-01", "reach-truck")
	f.must(err)
	if u.Status != "AVAILABLE" {
		t.Fatalf("truck at another site with no policy = %s", u.Status)
	}
}

func TestRegisterUnitRefusals(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	ctx := context.Background()
	for _, c := range []struct {
		name               string
		site, code, typeCd string
		is                 error
		slug               string
	}{
		{"key taken", site, "RT-01", "reach-truck", repository.ErrUnitAlreadyRegistered, "unit-already-registered"},
		{"unknown type", site, "RT-02", "nope", usecases.ErrTypeNotFound, "type-not-found"},
		{"bad unit code", site, "-x", "reach-truck", shared.ErrInvalidUnitCode, "invalid-unit"},
		{"bad site", " ", "RT-02", "reach-truck", shared.ErrInvalidSiteCode, "invalid-unit"},
		{"bad type code", site, "RT-02", "Not A Code", shared.ErrInvalidTypeCode, "invalid-type"},
	} {
		_, err := f.svc.RegisterUnit(ctx, c.site, c.code, c.typeCd)
		isErr(t, c.name, err, c.is)
		wantSlug(t, c.name, err, c.slug)
	}
	if _, err := f.svc.RegisterUnit(ctx, site, "RT-02", "nope"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a missing type is also a not-found: %v", err)
	}
	sameStrings(t, "events after refusals", f.events(), nil)
	if units, _ := f.ids.Minted(); units != 1 {
		t.Fatalf("a refused registration minted an id: %d minted", units)
	}
}

func TestTakeUnitOutOfServiceAndReturnToService(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.policy(site, true, 8)
	f.register("RT-01", "reach-truck")
	f.events()
	ctx := context.Background()
	out, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "DAMAGE")
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "OUT_OF_SERVICE" || out.Version != 2 || out.OutOfService == nil || out.OutOfService.Reason != "DAMAGE" || !out.OutOfService.Since.Equal(t0) {
		t.Fatalf("out of service view = %+v", out)
	}
	sameStrings(t, "events", f.events(), []string{"AvailabilityChanged"})
	_, err = f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR")
	isErr(t, "again", err, equipment.ErrAlreadyOutOfService)
	wantSlug(t, "again", err, "already-out-of-service")
	back, err := f.svc.ReturnUnitToService(ctx, site, "RT-01")
	if err != nil {
		t.Fatal(err)
	}
	if back.Status != "AWAITING_INSPECTION" || back.Version != 3 || back.OutOfService != nil {
		t.Fatalf("returned to a gated site = %+v, want AWAITING_INSPECTION", back)
	}
	_, err = f.svc.ReturnUnitToService(ctx, site, "RT-01")
	isErr(t, "return twice", err, equipment.ErrNotOutOfService)
	wantSlug(t, "return twice", err, "not-out-of-service")
	sameStrings(t, "events", f.events(), []string{"AvailabilityChanged"})
}

func TestReturnToServiceWithTheGateOffMakesAUnitAvailable(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	_, err := f.svc.TakeUnitOutOfService(context.Background(), site, "RT-01", "MAINTENANCE")
	f.must(err)
	back, err := f.svc.ReturnUnitToService(context.Background(), site, "RT-01")
	if err != nil || back.Status != "AVAILABLE" {
		t.Fatalf("returned = %+v, %v", back, err)
	}
}

func TestTakeUnitOutOfServiceRefusals(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	ctx := context.Background()
	for _, reason := range []string{"FAILED_INSPECTION", "DEFECT_REPORTED", "BOGUS", ""} {
		_, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", reason)
		isErr(t, "reason "+reason, err, equipment.ErrInvalidReason)
		wantSlug(t, "reason "+reason, err, "unknown-out-of-service-reason")
	}
	_, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-99", "REPAIR")
	isErr(t, "unknown unit", err, ports.ErrNotFound)
	wantSlug(t, "unknown unit", err, "not-found")
	sameStrings(t, "events after refusals", f.events(), nil)
}

// A unit in use belongs to a session, which this layer does not have yet: it is refused rather than taken out of
// service with the session still active, and it is left exactly as it was.
func TestAUnitInUseIsNotTakenOutOfServiceHere(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.signOn("RT-01")
	f.events()
	_, err := f.svc.TakeUnitOutOfService(context.Background(), site, "RT-01", "REPAIR")
	isErr(t, "take out of service while in use", err, usecases.ErrUnitInUse)
	wantSlug(t, "take out of service while in use", err, "unit-in-use")
	if got, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); got.Status != "IN_USE" || got.Version != 2 {
		t.Fatalf("the unit = %+v", got)
	}
	sameStrings(t, "events", f.events(), nil)
}

func (f *fixture) signOn(code string) { f.setUnitInUse(site, code, true) }

func TestChargingCycle(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.DefineType(context.Background(), cartInput())
	f.must(err)
	f.register("C-01", "picking-cart")
	f.events()
	ctx := context.Background()
	on, err := f.svc.StartCharging(ctx, site, "C-01")
	if err != nil || on.Status != "CHARGING" || on.Version != 2 {
		t.Fatalf("StartCharging = %+v, %v", on, err)
	}
	_, err = f.svc.StartCharging(ctx, site, "C-01")
	isErr(t, "start twice", err, equipment.ErrIllegalTransition)
	wantSlug(t, "start twice", err, "illegal-transition")
	off, err := f.svc.EndCharging(ctx, site, "C-01")
	if err != nil || off.Status != "AVAILABLE" || off.Version != 3 {
		t.Fatalf("EndCharging = %+v, %v", off, err)
	}
	_, err = f.svc.EndCharging(ctx, site, "C-01")
	isErr(t, "end twice", err, equipment.ErrIllegalTransition)
	sameStrings(t, "events", f.events(), []string{"AvailabilityChanged", "AvailabilityChanged"})
	_, err = f.svc.StartCharging(ctx, site, "C-99")
	isErr(t, "unknown unit", err, ports.ErrNotFound)
}

func TestGetUnitShowsThePassAndWhenItStopsCovering(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.policy(site, true, 4)
	f.register("RT-01", "reach-truck")
	pass := t0.Add(30 * time.Minute)
	f.clock.Set(pass)
	_, err := f.svc.SubmitInspection(context.Background(), usecases.SubmitInspectionInput{
		Site: site, UnitCode: "RT-01", AssociateID: "A-7", TemplateVersion: 1, Answers: map[string]string{"horn": "OK", "brakes": "OK"},
	})
	f.must(err)
	got, err := f.svc.GetUnit(context.Background(), site, "RT-01")
	if err != nil {
		t.Fatal(err)
	}
	if got.LastPassAt == nil || !got.LastPassAt.Equal(pass) || got.InspectionValidUntil == nil || !got.InspectionValidUntil.Equal(pass.Add(4*time.Hour)) {
		t.Fatalf("pass %v valid until %v, want %v and %v", got.LastPassAt, got.InspectionValidUntil, pass, pass.Add(4*time.Hour))
	}
}

func TestGetUnitMissAndBadKey(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.GetUnit(context.Background(), site, "RT-01")
	isErr(t, "miss", err, ports.ErrNotFound)
	_, err = f.svc.GetUnit(context.Background(), site, "-")
	isErr(t, "bad code", err, shared.ErrInvalidUnitCode)
}

func TestListUnitsPagesFiltersAndStaysInTheSite(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	_, err := f.svc.DefineType(ctx, cartInput())
	f.must(err)
	for _, code := range []string{"C-3", "C-1", "C-2"} {
		f.register(code, "picking-cart")
	}
	f.register("RT-1", "reach-truck")
	_, err = f.svc.RegisterUnit(ctx, "WH2", "C-1", "picking-cart")
	f.must(err)
	_, err = f.svc.TakeUnitOutOfService(ctx, site, "C-2", "REPAIR")
	f.must(err)
	var codes []string
	cursor := ""
	for range 5 {
		page, err := f.svc.ListUnits(ctx, usecases.ListUnitsQuery{Site: site, Limit: 3, Cursor: cursor})
		f.must(err)
		for _, u := range page.Items {
			codes = append(codes, u.Code)
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if want := []string{"C-1", "C-2", "C-3", "RT-1"}; !reflect.DeepEqual(codes, want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
	for name, c := range map[string]struct {
		q    usecases.ListUnitsQuery
		want int
	}{
		"by type":   {usecases.ListUnitsQuery{Site: site, TypeCode: "picking-cart"}, 3},
		"by status": {usecases.ListUnitsQuery{Site: site, Status: "OUT_OF_SERVICE"}, 1},
		"both":      {usecases.ListUnitsQuery{Site: site, TypeCode: "reach-truck", Status: "OUT_OF_SERVICE"}, 0},
		"no unit":   {usecases.ListUnitsQuery{Site: "WH9"}, 0},
	} {
		page, err := f.svc.ListUnits(ctx, c.q)
		if err != nil || len(page.Items) != c.want {
			t.Fatalf("%s: %d items, %v; want %d", name, len(page.Items), err, c.want)
		}
	}
	for name, q := range map[string]usecases.ListUnitsQuery{
		"no site": {}, "bad status": {Site: site, Status: "BROKEN"}, "bad type": {Site: site, TypeCode: "Not A Code"}, "bad limit": {Site: site, Limit: -4},
		"bad cursor": {Site: site, Cursor: "x"},
	} {
		_, err := f.svc.ListUnits(ctx, q)
		if err == nil || slug(err) == "?" {
			t.Fatalf("%s: error = %v, want a refusal with a slug", name, err)
		}
	}
}
