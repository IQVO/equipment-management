package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// A site that set nothing signs a truck on with no licence copy and no inspection, and raises exactly the sign-on and
// the unit's change to IN_USE, in that order.
func TestSignOnLegacySiteNeedsNoLicenceAndNoInspection(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	got, err := f.svc.SignOn(context.Background(), usecases.SignOnInput{Site: site, UnitCode: "RT-01", AssociateID: "A-1", StationID: "PACK-04"})
	f.must(err)
	if !got.Created || got.Session.ID != memory.SeqSessionID(1).String() || got.Session.Status != "ACTIVE" || got.Session.Version != 1 {
		t.Fatalf("SignOn = %+v", got)
	}
	wantLegacySession(t, got.Session)
	sameStrings(t, "events", f.events(), []string{"SignedOn", "AvailabilityChanged"})
	if u, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); u.Status != "IN_USE" || u.Version != 2 {
		t.Fatalf("the unit = %+v", u)
	}
	assertLockOrder(t, f.store)
}

func wantLegacySession(t *testing.T, s views.SessionView) {
	t.Helper()
	if s.UnitID != memory.SeqUnitID(1).String() || s.Site != site || s.UnitCode != "RT-01" || s.TypeCode != "reach-truck" || s.AssociateID != "A-1" ||
		s.StationID != "PACK-04" || !s.StartedAt.Equal(t0) || s.EndedAt != nil || s.EndedReason != "" {
		t.Fatalf("the session = %+v", s)
	}
	if want := []string{"access:LIFT_HIGH", "equip:reach-truck", "hu:pallet"}; !equalStrings(s.Capabilities, want) || s.Limits.MaxLoadKg != 1600 || s.Limits.Positions != 1 {
		t.Fatalf("grants and limits = %v %+v, want the type's snapshot %v", s.Capabilities, s.Limits, want)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The events carry the session first and then the unit's own change, both from this one unit of work.
func TestSignOnEventsAreTheSessionsThenTheUnits(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	f.signOn("RT-01")
	all := f.store.Appended()
	on, ok := all[len(all)-2].(session.SignedOn)
	if !ok || on.UnitStatus != "IN_USE" || on.Version != 1 || on.LicenceChecked || on.InspectionChecked {
		t.Fatalf("the first event = %#v", all[len(all)-2])
	}
	if all[len(all)-1].EventName() != "AvailabilityChanged" {
		t.Fatalf("the second event = %#v", all[len(all)-1])
	}
}

// The associate already on the unit gets their session back: no event, no change, no new id, whatever the key.
func TestSignOnByTheAssociateAlreadyOnTheUnitReturnsTheSession(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	first := f.signOn("RT-01")
	f.events()
	f.clock.Advance(time.Hour)
	again, err := f.signOnAs("RT-01", "op-RT-01")
	f.must(err)
	if again.Created || again.Session.ID != first.Session.ID || !again.Session.StartedAt.Equal(t0) {
		t.Fatalf("second sign-on = %+v, want the first session", again)
	}
	sameStrings(t, "events", f.events(), nil)
	if u, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); u.Version != 2 {
		t.Fatalf("the unit moved: %+v", u)
	}
	if got := f.ids.MintedSessions(); got != 1 {
		t.Fatalf("%d session ids minted, want 1", got)
	}
}

// Signing on again after signing off is a new session: the state, not a key, decides.
func TestSignOnAfterSignOffIsANewSession(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	first := f.signOn("RT-01")
	_, err := f.svc.SignOff(context.Background(), first.Session.ID, "")
	f.must(err)
	f.clock.Advance(time.Hour)
	second, err := f.signOnAs("RT-01", "op-RT-01")
	f.must(err)
	if !second.Created || second.Session.ID == first.Session.ID || second.Session.Version != 1 {
		t.Fatalf("sign-on after sign-off = %+v", second)
	}
}

// Each sign-on refusal answers its slug, changes nothing, raises nothing and mints no session id.
func TestSignOnRefusals(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	ctx := context.Background()
	_, err := f.svc.DefineType(ctx, cartInput())
	f.must(err)
	for _, code := range []string{"RT-OK", "RT-OOS", "RT-USE", "RT-CHG", "RT-NEW", "RT-OTHER"} {
		f.register(code, "reach-truck")
	}
	f.register("C-01", "picking-cart")
	_, err = f.svc.TakeUnitOutOfService(ctx, site, "RT-OOS", "REPAIR")
	f.must(err)
	_, err = f.signOnAs("RT-USE", "op-use")
	f.must(err)
	_, err = f.svc.StartCharging(ctx, site, "RT-CHG")
	f.must(err)
	_, err = f.signOnAs("RT-OTHER", "busy")
	f.must(err)
	f.events()
	for _, c := range []struct {
		name      string
		unit, who string
		station   string
		is        error
		slug      string
	}{
		{"malformed associate", "RT-OK", " ", "", shared.ErrInvalidAssociateID, "invalid-associate-id"},
		{"malformed station", "RT-OK", "A-1", "bad\tstation", shared.ErrInvalidStationID, "invalid-station-id"},
		{"unit unknown", "RT-99", "A-1", "", ports.ErrNotFound, "not-found"},
		{"unit out of service", "RT-OOS", "A-1", "", session.ErrUnitOutOfService, "unit-out-of-service"},
		{"unit in use by another", "RT-USE", "A-1", "", session.ErrUnitInUse, "unit-in-use"},
		{"unit charging", "RT-CHG", "A-1", "", session.ErrUnitNotAvailable, "unit-not-available"},
		{"associate on another unit", "RT-OK", "busy", "", session.ErrAssociateAlreadySignedOn, "associate-already-signed-on"},
		{"a refusal of the unit comes before the associate's", "RT-USE", "busy", "", session.ErrUnitInUse, "unit-in-use"},
	} {
		_, err := f.svc.SignOn(ctx, usecases.SignOnInput{Site: site, UnitCode: c.unit, AssociateID: c.who, StationID: c.station})
		isErr(t, c.name, err, c.is)
		wantSlug(t, c.name, err, c.slug)
		if p, _ := usecases.Describe(err); p.Final != (c.slug == "invalid-associate-id" || c.slug == "invalid-station-id") {
			t.Errorf("%s: replay class final = %v", c.name, p.Final)
		}
	}
	sameStrings(t, "events after refusals", f.events(), nil)
	if got := f.ids.MintedSessions(); got != 2 { // RT-USE and RT-OTHER only
		t.Fatalf("%d session ids minted, refusals must burn none (2 expected from the setup)", got)
	}
	assertLockOrder(t, f.store)
}

// The licence refusals come from the copy, only when the site checks licences and the type names one, and a type
// without a licence is never held to them.
func TestSignOnLicenceRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	_, err := f.svc.DefineType(ctx, cartInput())
	f.must(err)
	f.register("RT-01", "reach-truck")
	f.register("C-01", "picking-cart")
	f.licenceFeedLive()
	_, err = f.sitePolicy(true, false, 8, 12)
	f.must(err)
	f.grant("expired", "reach-truck", 1, t0.Add(-time.Minute))
	f.grant("fine", "reach-truck", 1, t0.Add(time.Hour))
	_, err = f.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: "later", Qualification: "reach-truck", ValidFrom: t0.Add(time.Hour), Version: 1})
	f.must(err)
	_, err = f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "revoked", Qualification: "reach-truck", At: t0, Version: 1})
	f.must(err)
	f.grant("elsewhere", "forklift", 1, time.Time{})
	f.events()
	for _, c := range []struct {
		who, slug string
		is        error
	}{
		{"nobody", "licence-missing", session.ErrLicenceMissing},
		{"revoked", "licence-missing", session.ErrLicenceMissing},
		{"elsewhere", "licence-missing", session.ErrLicenceMissing},
		{"expired", "licence-expired", session.ErrLicenceExpired},
		{"later", "licence-not-yet-valid", session.ErrLicenceNotYetValid},
	} {
		_, err := f.signOnAs("RT-01", c.who)
		isErr(t, c.who, err, c.is)
		wantSlug(t, c.who, err, c.slug)
	}
	if got, err := f.signOnAs("C-01", "nobody"); err != nil || !got.Created {
		t.Fatalf("a type without a licence refused an associate with none: %+v, %v", got, err)
	}
	on, err := f.signOnAs("RT-01", "fine")
	f.must(err)
	sameStrings(t, "events", f.events(), []string{"SignedOn", "AvailabilityChanged", "SignedOn", "AvailabilityChanged"})
	if ev, ok := f.store.Appended()[len(f.store.Appended())-2].(session.SignedOn); !ok || !ev.LicenceChecked || on.Session.ID == "" {
		t.Fatalf("the sign-on event says the licence was not checked: %#v", ev)
	}
	assertLockOrder(t, f.store)
}

// A site with the gate on needs a fresh pass for a type that requires a check, and the refusal says until when the
// last one held.
func TestSignOnInspectionRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	_, err := f.sitePolicy(false, true, 4, 12)
	f.must(err)
	f.register("RT-02", "reach-truck") // registered awaiting inspection
	_, err = f.signOnAs("RT-02", "A-1")
	isErr(t, "awaiting", err, session.ErrInspectionRequired)
	wantSlug(t, "awaiting", err, "inspection-required")
	// RT-01 was registered before the gate: available, with no pass.
	_, err = f.signOnAs("RT-01", "A-1")
	isErr(t, "no pass", err, session.ErrInspectionRequired)
	var need *session.InspectionRequired
	if !errors.As(err, &need) || need.HasPass {
		t.Fatalf("a unit with no pass says it has one: %+v", need)
	}
	if _, err := f.submit("RT-02", 1, allOK()); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(4*time.Hour - time.Nanosecond)
	if _, err := f.signOnAs("RT-02", "A-1"); err != nil {
		t.Fatalf("a pass a nanosecond before the limit refused: %v", err)
	}
	_, err = f.svc.SignOff(ctx, memory.SeqSessionID(1).String(), "")
	f.must(err)
	f.clock.Advance(time.Nanosecond)
	_, err = f.signOnAs("RT-02", "A-1")
	isErr(t, "stale", err, session.ErrInspectionRequired)
	if !errors.As(err, &need) || !need.HasPass || !need.ValidUntil.Equal(t0.Add(4*time.Hour)) {
		t.Fatalf("a stale pass says %+v, want it held until %v", need, t0.Add(4*time.Hour))
	}
	assertLockOrder(t, f.store)
}

// When a world breaks several rows the first of the design's order is the one answered.
func TestSignOnAnswersTheFirstRefusalOfTheOrder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.register("RT-02", "reach-truck")
	f.licenceFeedLive()
	_, err := f.sitePolicy(true, true, 8, 12)
	f.must(err)
	f.register("RT-03", "reach-truck") // awaiting inspection, gate on
	_, err = f.svc.TakeUnitOutOfService(ctx, site, "RT-02", "REPAIR")
	f.must(err)
	// RT-01: the associate has no licence and the unit no pass: the licence (row 6) is before the pass (row 7).
	_, err = f.signOnAs("RT-01", "A-1")
	wantSlug(t, "licence before pass", err, "licence-missing")
	// RT-03: awaiting with the gate on is row 4, before the licence.
	_, err = f.signOnAs("RT-03", "A-1")
	wantSlug(t, "awaiting before licence", err, "inspection-required")
	// RT-02: out of service is row 1, before everything.
	_, err = f.signOnAs("RT-02", "A-1")
	wantSlug(t, "out of service first", err, "unit-out-of-service")
}

// Two sign-ons that race past the lookups are caught by the store's two rules and answer the same refusals.
func TestTheStoresActiveRulesAreTheRacingSignOnsRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		race error
		is   error
		slug string
	}{
		{"unit", repository.ErrUnitHasActiveSession, session.ErrUnitInUse, "unit-in-use"},
		{"associate", repository.ErrAssociateHasActiveSession, session.ErrAssociateAlreadySignedOn, "associate-already-signed-on"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixtureWith(t, nil)
			f.withTruckType()
			f.register("RT-01", "reach-truck")
			f.events()
			f.svc = usecases.NewService(usecases.Deps{
				Types: f.store.Types(), Units: f.store.Units(), Templates: f.store.Templates(), Inspections: f.store.Inspections(), Policies: f.store.Policies(),
				Sessions: racedSessions{f.store.Sessions(), c.race}, Licences: f.store.Licences(), Feed: f.store.Feed(), UoW: f.store, Clock: f.clock, Ids: f.ids, Events: f.store,
			})
			_, err := f.signOnAs("RT-01", "A-1")
			isErr(t, "raced sign-on", err, c.is)
			wantSlug(t, "raced sign-on", err, c.slug)
			isErr(t, "raced sign-on keeps the cause", err, c.race)
			sameStrings(t, "events", f.events(), nil)
			if u, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); u.Status != "AVAILABLE" || u.Version != 1 {
				t.Fatalf("the refused sign-on left the unit %+v", u)
			}
		})
	}
}

// racedSessions refuses every insert as the store would when another sign-on committed first.
type racedSessions struct {
	ports.SessionRepo
	err error
}

func (r racedSessions) Save(context.Context, *session.Session, int64) error { return r.err }
