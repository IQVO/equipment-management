package usecases_test

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The Reader is the read-only face of the use cases the MCP server is built over (ADR 0014): it is built from the four
// read ports only, so no unit of work, clock, id generator, event sink or licence port can reach it, and its method set
// is exactly the six reads below. Each read answers what the Service answers.

// readerOf builds a Reader over the repositories of the fixture's store.
func readerOf(f *fixture) *usecases.Reader {
	return usecases.NewReader(usecases.ReadDeps{
		Units: f.store.Units(), Policies: f.store.Policies(), Sessions: f.store.Sessions(), Templates: f.store.Templates(),
	})
}

// seeded is a fixture with a checklist, a type that needs a pre-use check, two units, a site policy and one session.
func seeded(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	ctx := context.Background()
	_, err := f.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: "pre-use", Version: 1, Title: "Pre-use check", Items: []usecases.ItemInput{{Code: "horn", Text: "The horn sounds", Required: true}}})
	f.must(err)
	_, err = f.svc.DefineType(ctx, usecases.TypeInput{Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:LIFT_HIGH"},
		MaxLoadKg: 1600, Positions: 1, LicenceQualification: "reach-truck", RequiresPreUseCheck: true, ChecklistTemplateID: "pre-use", ChecklistTemplateVersion: 1})
	f.must(err)
	for _, code := range []string{"RT-01", "RT-02"} {
		_, err = f.svc.RegisterUnit(ctx, site, code, "reach-truck")
		f.must(err)
	}
	f.policy(site, false, 8)
	_, err = f.svc.SignOn(ctx, usecases.SignOnInput{Site: site, UnitCode: "RT-02", AssociateID: "A-1"})
	f.must(err)
	return f
}

func TestTheReaderAnswersWhatTheServiceAnswers(t *testing.T) {
	f := seeded(t)
	r, ctx := readerOf(f), context.Background()
	assertUnitReads(t, f, r)
	wantSessions, err := f.svc.ListSessions(ctx, usecases.ListSessionsQuery{Site: site, Status: "ACTIVE"})
	f.must(err)
	gotSessions, err := r.ListSessions(ctx, usecases.ListSessionsQuery{Site: site, Status: "ACTIVE"})
	f.must(err)
	if len(gotSessions.Items) != 1 || !reflect.DeepEqual(gotSessions, wantSessions) {
		t.Fatalf("ListSessions = %+v, the Service answers %+v", gotSessions, wantSessions)
	}
	id := wantSessions.Items[0].ID
	if got, err := r.GetSession(ctx, id); err != nil || got.ID != id || got.AssociateID != "A-1" {
		t.Fatalf("GetSession = %+v %v", got, err)
	}
	if got, err := r.GetSitePolicy(ctx, site); err != nil || got.InspectionValidityHours != 8 {
		t.Fatalf("GetSitePolicy = %+v %v", got, err)
	}
	if got, err := r.GetTemplate(ctx, "pre-use", 1); err != nil || got.Title != "Pre-use check" || len(got.Items) != 1 {
		t.Fatalf("GetTemplate = %+v %v", got, err)
	}
}

func assertUnitReads(t *testing.T, f *fixture, r *usecases.Reader) {
	t.Helper()
	ctx := context.Background()
	wantUnits, err := f.svc.ListUnits(ctx, usecases.ListUnitsQuery{Site: site, Status: "IN_USE"})
	f.must(err)
	gotUnits, err := r.ListUnits(ctx, usecases.ListUnitsQuery{Site: site, Status: "IN_USE"})
	f.must(err)
	if len(gotUnits.Items) != 1 || !reflect.DeepEqual(gotUnits, wantUnits) {
		t.Fatalf("ListUnits = %+v, the Service answers %+v", gotUnits, wantUnits)
	}
	wantUnit, _ := f.svc.GetUnit(ctx, site, "RT-02")
	if got, err := r.GetUnit(ctx, site, "RT-02"); err != nil || got.Status != "IN_USE" || !reflect.DeepEqual(got, wantUnit) {
		t.Fatalf("GetUnit = %+v %v, the Service answers %+v", got, err, wantUnit)
	}
}

func TestTheReaderRefusesWhatTheServiceRefuses(t *testing.T) {
	r, ctx := readerOf(seeded(t)), context.Background()
	if _, err := r.GetUnit(ctx, site, "RT-99"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("an unknown unit = %v, want a not-found", err)
	}
	if _, err := r.GetSession(ctx, "not-a-uuid"); !errors.Is(err, shared.ErrInvalidSessionID) {
		t.Fatalf("a malformed session id = %v, want a refusal", err)
	}
	if _, err := r.GetTemplate(ctx, "pre-use", 9); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("an unpublished template version = %v, want a not-found", err)
	}
	if _, err := r.ListUnits(ctx, usecases.ListUnitsQuery{Site: site, Status: "FLYING"}); !errors.Is(err, usecases.ErrInvalidQuery) {
		t.Fatalf("an unknown status = %v, want ErrInvalidQuery", err)
	}
	if _, err := r.ListSessions(ctx, usecases.ListSessionsQuery{Site: site, Status: "FLYING"}); !errors.Is(err, usecases.ErrInvalidQuery) {
		t.Fatalf("an unknown session status = %v, want ErrInvalidQuery", err)
	}
	if _, err := r.GetSitePolicy(ctx, "  "); err == nil {
		t.Fatal("a blank site was accepted")
	}
}

// The method set is the whole surface: a seventh method, above all a write, fails here before it can be wired.
func TestTheReaderHasExactlyTheSixReads(t *testing.T) {
	typ := reflect.TypeOf(&usecases.Reader{})
	var got []string
	for i := 0; i < typ.NumMethod(); i++ {
		got = append(got, typ.Method(i).Name)
	}
	sort.Strings(got)
	want := []string{"GetSession", "GetSitePolicy", "GetTemplate", "GetUnit", "ListSessions", "ListUnits"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the Reader's methods = %v, want %v", got, want)
	}
	deps := reflect.TypeOf(usecases.ReadDeps{})
	var fields []string
	for i := 0; i < deps.NumField(); i++ {
		fields = append(fields, deps.Field(i).Name)
	}
	sort.Strings(fields)
	if wantPorts := []string{"Policies", "Sessions", "Templates", "Units"}; !reflect.DeepEqual(fields, wantPorts) {
		t.Fatalf("ReadDeps fields = %v, want %v: a read port was added, or a write port", fields, wantPorts)
	}
}
