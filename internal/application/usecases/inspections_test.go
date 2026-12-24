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
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func allOK() map[string]string { return map[string]string{"horn": "OK", "brakes": "OK"} }

func (f *fixture) submit(code string, version int, answers map[string]string) (views.RecordedView, error) {
	f.t.Helper()
	return f.svc.SubmitInspection(context.Background(), usecases.SubmitInspectionInput{
		Site: site, UnitCode: code, AssociateID: "A-7", TemplateVersion: version, Answers: answers,
	})
}

func TestAPassMakesAnAwaitingUnitAvailableAndRecordsThePass(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.policy(site, true, 8)
	f.register("RT-01", "reach-truck")
	f.events()
	f.clock.Set(t0.Add(time.Hour))
	got, err := f.submit("RT-01", 1, allOK())
	if err != nil {
		t.Fatal(err)
	}
	want := views.InspectionView{
		ID: memory.SeqInspectionID(1).String(), UnitID: memory.SeqUnitID(1).String(), Site: site, TemplateID: "pre-use", TemplateVersion: 1,
		AssociateID: "A-7", Answers: allOK(), Result: "PASS", RecordedAt: t0.Add(time.Hour),
	}
	if !reflect.DeepEqual(got.Inspection, want) {
		t.Fatalf("inspection = %+v, want %+v", got.Inspection, want)
	}
	validUntil := t0.Add(9 * time.Hour)
	if wantOutcome := (views.RecordedView{Inspection: want, UnitCode: "RT-01", UnitStatus: "AVAILABLE", UnitVersion: 2, ValidUntil: &validUntil}); !reflect.DeepEqual(got, wantOutcome) {
		t.Fatalf("outcome = %+v, want %+v", got, wantOutcome)
	}
	sameStrings(t, "events", f.events(), []string{"PreUseInspectionRecorded", "AvailabilityChanged"})
	unit, _ := f.svc.GetUnit(context.Background(), site, "RT-01")
	if unit.Status != "AVAILABLE" || unit.LastPassAt == nil || !unit.LastPassAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("unit = %+v", unit)
	}
}

// A pass on an available unit refreshes the pass: the unit's version moves and the inspection's event carries it, but
// no status changed, so there is no availability event.
func TestAPassOnAnAvailableUnitRefreshesItWithoutAnAvailabilityEvent(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	if _, err := f.submit("RT-01", 1, allOK()); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(2 * time.Hour)
	got, err := f.submit("RT-01", 1, allOK())
	if err != nil || got.UnitStatus != "AVAILABLE" || got.UnitVersion != 3 {
		t.Fatalf("second pass = %+v, %v", got, err)
	}
	sameStrings(t, "events", f.events(), []string{"PreUseInspectionRecorded", "PreUseInspectionRecorded"})
	unit, _ := f.svc.GetUnit(context.Background(), site, "RT-01")
	if unit.Version != 3 || !unit.LastPassAt.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("unit = %+v", unit)
	}
}

// A failed inspection is a successful record that takes the unit out of service, whatever the site's policy says:
// a recorded safety finding is never ignored.
func TestAFailTakesTheUnitOutOfServiceWithOrWithoutAPolicy(t *testing.T) {
	for _, gate := range []bool{false, true} {
		f := newFixture(t)
		f.withTruckType()
		if gate {
			f.policy(site, true, 8)
		}
		f.register("RT-01", "reach-truck")
		f.events()
		got, err := f.submit("RT-01", 1, map[string]string{"horn": "DEFECT", "brakes": "OK", "mirror": "DEFECT"})
		if err != nil {
			t.Fatalf("gate %v: %v", gate, err)
		}
		if got.Inspection.Result != "FAIL" || !reflect.DeepEqual(got.Inspection.FailedItemCodes, []string{"horn"}) ||
			!reflect.DeepEqual(got.Inspection.AdvisoryItemCodes, []string{"mirror"}) || got.ValidUntil != nil {
			t.Fatalf("gate %v: inspection = %+v", gate, got)
		}
		if got.UnitStatus != "OUT_OF_SERVICE" || got.UnitVersion != 2 {
			t.Fatalf("gate %v: outcome = %+v", gate, got)
		}
		sameStrings(t, "events", f.events(), []string{"PreUseInspectionRecorded", "AvailabilityChanged"})
		unit, _ := f.svc.GetUnit(context.Background(), site, "RT-01")
		if unit.OutOfService == nil || unit.OutOfService.Reason != "FAILED_INSPECTION" || unit.LastPassAt != nil {
			t.Fatalf("gate %v: unit = %+v", gate, unit)
		}
	}
}

func TestSubmitInspectionPreconditionsComeInTheDesignOrder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	_, err := f.svc.DefineType(ctx, cartInput())
	f.must(err)
	f.register("C-01", "picking-cart")
	for _, code := range []string{"RT-OOS", "RT-USE", "RT-CHG", "RT-OK"} {
		f.register(code, "reach-truck")
	}
	_, err = f.svc.TakeUnitOutOfService(ctx, site, "RT-OOS", "REPAIR")
	f.must(err)
	f.signOn("RT-USE")
	_, err = f.svc.StartCharging(ctx, site, "RT-CHG")
	f.must(err)
	f.events()
	for _, c := range []struct {
		name    string
		code    string
		version int
		answers map[string]string
		is      error
		slug    string
	}{
		{"unknown unit", "RT-99", 1, allOK(), ports.ErrNotFound, "not-found"},
		{"type needs no check", "C-01", 1, allOK(), usecases.ErrInspectionNotRequired, "inspection-not-required"},
		{"out of service", "RT-OOS", 1, allOK(), usecases.ErrUnitOutOfService, "unit-out-of-service"},
		{"in use", "RT-USE", 1, allOK(), usecases.ErrUnitInUse, "unit-in-use"},
		{"charging", "RT-CHG", 1, allOK(), usecases.ErrUnitNotAvailable, "unit-not-available"},
		{"stale checklist version", "RT-OK", 2, allOK(), usecases.ErrTemplateVersionStale, "template-version-stale"},
		{"no checklist version", "RT-OK", 0, allOK(), usecases.ErrTemplateVersionStale, "template-version-stale"},
		{"a state refusal beats a stale version", "RT-OOS", 2, map[string]string{}, usecases.ErrUnitOutOfService, "unit-out-of-service"},
		{"a stale version beats a bad answer", "RT-OK", 2, map[string]string{"horn": "MAYBE"}, usecases.ErrTemplateVersionStale, "template-version-stale"},
		{"required item unanswered", "RT-OK", 1, map[string]string{"horn": "OK"}, inspection.ErrRequiredItemUnanswered, "required-item-unanswered"},
		{"unknown item", "RT-OK", 1, map[string]string{"horn": "OK", "brakes": "OK", "wheel": "OK"}, inspection.ErrUnknownItem, "unknown-item"},
		{"N/A not allowed", "RT-OK", 1, map[string]string{"horn": "NOT_APPLICABLE", "brakes": "OK"}, inspection.ErrNotApplicableNotAllowed, "not-applicable-not-allowed"},
		{"not an answer", "RT-OK", 1, map[string]string{"horn": "maybe", "brakes": "OK"}, inspection.ErrInvalidAnswer, "invalid-answer"},
	} {
		_, err := f.submit(c.code, c.version, c.answers)
		isErr(t, c.name, err, c.is)
		wantSlug(t, c.name, err, c.slug)
	}
	sameStrings(t, "events after refusals", f.events(), nil)
	page, err := f.svc.ListInspections(ctx, usecases.ListInspectionsQuery{Site: site, UnitCode: "RT-OK"})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("a refused submission stored an inspection: %+v, %v", page, err)
	}
	if got, _ := f.svc.GetUnit(ctx, site, "RT-OK"); got.Version != 1 || got.LastPassAt != nil {
		t.Fatalf("a refused submission changed the unit: %+v", got)
	}
}

func TestSubmitInspectionRefusesAMalformedRequestBeforeAnyWork(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	for _, c := range []struct {
		name string
		in   usecases.SubmitInspectionInput
		is   error
		slug string
	}{
		{"no associate", usecases.SubmitInspectionInput{Site: site, UnitCode: "RT-01", AssociateID: " ", TemplateVersion: 1, Answers: allOK()}, shared.ErrInvalidAssociateID, "invalid-associate-id"},
		{"bad unit code", usecases.SubmitInspectionInput{Site: site, UnitCode: "-", AssociateID: "A-7", TemplateVersion: 1, Answers: allOK()}, shared.ErrInvalidUnitCode, "invalid-unit"},
		{"bad site", usecases.SubmitInspectionInput{Site: "", UnitCode: "RT-01", AssociateID: "A-7", TemplateVersion: 1, Answers: allOK()}, shared.ErrInvalidSiteCode, "invalid-unit"},
	} {
		_, err := f.svc.SubmitInspection(context.Background(), c.in)
		isErr(t, c.name, err, c.is)
		wantSlug(t, c.name, err, c.slug)
	}
	got, err := f.svc.SubmitInspection(context.Background(), usecases.SubmitInspectionInput{Site: site, UnitCode: "RT-01", AssociateID: "  A-7  ", TemplateVersion: 1, Answers: allOK()})
	if err != nil || got.Inspection.AssociateID != "A-7" {
		t.Fatalf("an associate id is trimmed: %+v, %v", got, err)
	}
}

// An inspection that cannot leave through the outbox is not recorded: the unit and the inspection roll back with
// the event.
func TestSubmitInspectionRollsBackWhenTheOutboxFails(t *testing.T) {
	boom := errors.New("outbox down")
	sink := &failingSink{err: boom}
	f := newFixtureWith(t, func(s ports.EventSink) ports.EventSink { sink.inner = s; return sink })
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.events()
	sink.broken = true
	_, err := f.submit("RT-01", 1, allOK())
	isErr(t, "submit", err, boom)
	if page, _ := f.svc.ListInspections(context.Background(), usecases.ListInspectionsQuery{Site: site, UnitCode: "RT-01"}); len(page.Items) != 0 {
		t.Fatalf("an inspection survived a failed unit of work: %+v", page)
	}
	if unit, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); unit.Version != 1 || unit.LastPassAt != nil {
		t.Fatalf("the unit survived a failed unit of work changed: %+v", unit)
	}
	sameStrings(t, "events", f.events(), nil)
}

// failingSink passes every call to the inner sink until it is broken, and fails every call after that.
type failingSink struct {
	inner  ports.EventSink
	broken bool
	err    error
}

func (s *failingSink) Append(ctx context.Context, evs ...ports.Event) error {
	if s.broken {
		return s.err
	}
	return s.inner.Append(ctx, evs...)
}

func TestGetAndListInspections(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.register("RT-02", "reach-truck")
	var firstID string
	for i, code := range []string{"RT-01", "RT-01", "RT-02", "RT-01"} {
		f.clock.Set(t0.Add(time.Duration(i) * time.Hour))
		got, err := f.submit(code, 1, allOK())
		f.must(err)
		if i == 0 {
			firstID = got.Inspection.ID
		}
	}
	one, err := f.svc.GetInspection(ctx, firstID)
	if err != nil || one.ID != firstID || one.Answers["horn"] != "OK" || !one.RecordedAt.Equal(t0) {
		t.Fatalf("GetInspection = %+v, %v", one, err)
	}
	var times []time.Time
	cursor := ""
	for range 4 {
		page, err := f.svc.ListInspections(ctx, usecases.ListInspectionsQuery{Site: site, UnitCode: "RT-01", Limit: 2, Cursor: cursor})
		f.must(err)
		for _, in := range page.Items {
			times = append(times, in.RecordedAt)
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	want := []time.Time{t0.Add(3 * time.Hour), t0.Add(time.Hour), t0}
	if len(times) != 3 || !times[0].Equal(want[0]) || !times[1].Equal(want[1]) || !times[2].Equal(want[2]) {
		t.Fatalf("recorded at %v, want newest first %v", times, want)
	}
	_, err = f.svc.GetInspection(ctx, "0194f3c2-7b1a-7c3e-9a5d-0000000000ff")
	isErr(t, "miss", err, ports.ErrNotFound)
	_, err = f.svc.GetInspection(ctx, "nope")
	isErr(t, "bad id", err, shared.ErrInvalidInspectionID)
	wantSlug(t, "bad id", err, "not-found")
	_, err = f.svc.ListInspections(ctx, usecases.ListInspectionsQuery{Site: site, UnitCode: "RT-99"})
	isErr(t, "unknown unit", err, ports.ErrNotFound)
	for name, q := range map[string]usecases.ListInspectionsQuery{
		"bad limit": {Site: site, UnitCode: "RT-01", Limit: 900}, "bad cursor": {Site: site, UnitCode: "RT-01", Cursor: "zzz"},
	} {
		_, err := f.svc.ListInspections(ctx, q)
		isErr(t, name, err, usecases.ErrInvalidQuery)
	}
}

// A unit that keeps its pass through a sign-off is not touched by an inspection of another unit.
func TestAnInspectionOnlyChangesItsOwnUnit(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.register("RT-02", "reach-truck")
	if _, err := f.submit("RT-01", 1, allOK()); err != nil {
		t.Fatal(err)
	}
	other, _ := f.svc.GetUnit(context.Background(), site, "RT-02")
	if other.Version != 1 || other.LastPassAt != nil || other.Status != string(equipment.StatusAvailable) {
		t.Fatalf("RT-02 = %+v", other)
	}
}
