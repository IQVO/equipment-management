package usecases_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

var t0 = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

const site = "WH1"

// tester is what the fixture needs of a *testing.T and of a *rapid.T alike.
type tester interface {
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}

type fixture struct {
	t     tester
	svc   *usecases.Service
	store *memory.Store
	clock *memory.FixedClock
	ids   *memory.SeqIds
	seen  int // how many committed events events() has returned already
}

func newFixture(t tester) *fixture {
	t.Helper()
	return newFixtureWith(t, nil)
}

// newFixtureWith builds the service over the twin; wrap, when set, replaces the event sink (a test breaks it).
func newFixtureWith(t tester, wrap func(ports.EventSink) ports.EventSink) *fixture {
	t.Helper()
	s, clock, ids := memory.NewStore(), memory.NewFixedClock(t0), memory.NewSeqIds()
	var sink ports.EventSink = s
	if wrap != nil {
		sink = wrap(s)
	}
	svc := usecases.NewService(usecases.Deps{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), UoW: s, Clock: clock, Ids: ids, Events: sink,
	})
	return &fixture{t: t, svc: svc, store: s, clock: clock, ids: ids}
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

// policy sets the policy of the site: the gate and the validity window, as a site would have changed it.
func (f *fixture) policy(at string, gate bool, validityHours int) {
	f.setPolicy(at, gate, validityHours)
}

func (f *fixture) setPolicy(at string, gate bool, validityHours int) {
	f.t.Helper()
	ctx := context.Background()
	f.must(f.store.Do(ctx, func(ctx context.Context) error {
		p, err := f.store.Policies().Get(ctx, shared.SiteCode(at))
		loaded := int64(0)
		if err == nil {
			loaded = int64(p.Version())
		} else if p, err = policy.Default(shared.SiteCode(at)); err != nil {
			return err
		}
		changed, err := p.Change(policy.Settings{PreUseGate: gate, InspectionValidityHours: validityHours, SessionMaxHours: 12}, false)
		if err != nil || !changed {
			return err
		}
		return f.store.Policies().Save(ctx, p, loaded)
	}))
}

// events returns the names of the events committed since the last call.
func (f *fixture) events() []string {
	f.t.Helper()
	all := f.store.EventNames()
	fresh := all[f.seen:]
	f.seen = len(all)
	return fresh
}

func cartInput() usecases.TypeInput {
	return usecases.TypeInput{Code: "picking-cart", Name: "Picking cart", Class: "MOBILE_AID"}
}

// truckInput is a reach truck pinning version pin of the checklist "pre-use".
func truckInput(pin int) usecases.TypeInput {
	return usecases.TypeInput{
		Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:lift-high", "hu:pallet"},
		MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1, LicenceQualification: "reach-truck", RequiresPreUseCheck: true,
		ChecklistTemplateID: "pre-use", ChecklistTemplateVersion: pin,
	}
}

// checklist is the checklist every inspection test answers: horn is required and takes no N/A, brakes is required
// and takes N/A, mirror is optional.
func checklist(version int) usecases.TemplateInput {
	return usecases.TemplateInput{ID: "pre-use", Version: version, Title: "Pre-use check", Items: []usecases.ItemInput{
		{Code: "horn", Text: "The horn sounds", Required: true},
		{Code: "brakes", Text: "The brakes hold", Required: true, AllowNotApplicable: true},
		{Code: "mirror", Text: "The mirror is clean", AllowNotApplicable: true},
	}}
}

// withTruckType publishes version 1 of the checklist and defines the reach truck type that pins it.
func (f *fixture) withTruckType() {
	f.t.Helper()
	ctx := context.Background()
	if _, err := f.svc.PublishTemplate(ctx, checklist(1)); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.DefineType(ctx, truckInput(1)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) register(code, typeCode string) views.UnitView {
	f.t.Helper()
	u, err := f.svc.RegisterUnit(context.Background(), site, code, typeCode)
	if err != nil {
		f.t.Fatal(err)
	}
	return u
}

func isErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: error = %v, want %v", what, err, want)
	}
}

func slug(err error) string {
	p, ok := usecases.Describe(err)
	if !ok {
		return "?"
	}
	return p.Slug
}

func wantSlug(t *testing.T, what string, err error, want string) {
	t.Helper()
	if err == nil || slug(err) != want {
		t.Fatalf("%s: error = %v (slug %q), want slug %q", what, err, slug(err), want)
	}
}

func sameStrings(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

// signOnAs signs the associate on to the unit of the suite's site.
func (f *fixture) signOnAs(unit, who string) (views.SignedOnView, error) {
	f.t.Helper()
	return f.svc.SignOn(context.Background(), usecases.SignOnInput{Site: site, UnitCode: unit, AssociateID: who})
}

// signOn signs an associate named after the unit on to it; it must succeed.
func (f *fixture) signOn(code string) views.SignedOnView {
	f.t.Helper()
	got, err := f.signOnAs(code, "op-"+code)
	f.must(err)
	return got
}

// licenceFeedLive applies one grant that nobody needs, so the feed has delivered and a site may check licences.
func (f *fixture) licenceFeedLive() {
	f.t.Helper()
	_, err := f.svc.ApplyLicenceGrant(context.Background(), usecases.GrantInput{AssociateID: "feed-probe", Qualification: "probe", ValidFrom: t0.Add(-time.Hour), Version: 1})
	f.must(err)
	f.events()
}

// sitePolicy changes the policy of the suite's site through the use case, at the version it is at.
func (f *fixture) sitePolicy(licenceCheck, gate bool, validityHours, capHours int) (views.PolicyView, error) {
	f.t.Helper()
	ctx := context.Background()
	cur, err := f.svc.GetSitePolicy(ctx, site)
	f.must(err)
	return f.svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{
		Site: site, LicenceCheck: licenceCheck, PreUseGate: gate, InspectionValidityHours: validityHours, SessionMaxHours: capHours, ExpectedVersion: cur.Version,
	})
}

// grant gives the associate the qualification from an hour ago, until the given instant (zero: no end).
func (f *fixture) grant(who, qualification string, version int64, until time.Time) {
	f.t.Helper()
	_, err := f.svc.ApplyLicenceGrant(context.Background(), usecases.GrantInput{AssociateID: who, Qualification: qualification, ValidFrom: t0.Add(-time.Hour), ValidUntil: until, Version: version})
	f.must(err)
}

// assertLockOrder checks every unit of work the twin saw against the order of ADR 0004: ranks never go down within one
// unit of work, and rows of one rank are taken in ascending key order.
func assertLockOrder(t tester, store *memory.Store) {
	t.Helper()
	for i, group := range store.LockOrders() {
		for j := 1; j < len(group); j++ {
			prev, cur := group[j-1], group[j]
			if cur.Rank < prev.Rank || (cur.Rank == prev.Rank && cur.Key < prev.Key) {
				t.Fatalf("unit of work %d took %+v after %+v: licence, then unit, then session, ascending within a rank (%+v)", i, cur, prev, group)
			}
		}
	}
}
