package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

// RunInspectionRepoContract runs the contract of ports.InspectionRepo.
func RunInspectionRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"inspections-miss-is-not-found": inspectionMiss, "inspections-round-trip": inspectionRoundTrip,
		"inspections-add-twice": inspectionAddTwice, "inspections-list-newest-first-and-paging": inspectionListPaging,
		"inspections-list-invalid-limit": inspectionListInvalid, "inspections-are-append-only": inspectionsAreAppendOnly,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func inspectionMiss(t *testing.T, e Env) {
	if _, err := e.Inspections.Get(context.Background(), inspectionID(1)); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Get of a missing inspection = %v, want ErrNotFound", err)
	}
}

// An inspection comes back equal: the answers, the failed and advisory items and the instant it was recorded at.
func inspectionRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	zone := time.FixedZone("BRT", -3*3600)
	in := record(t, 1, 1, time.Date(2026, 12, 22, 9, 30, 15, 123456000, zone))
	must(t, e.Inspections.Add(ctx, in))
	got, err := e.Inspections.Get(ctx, inspectionID(1))
	if err != nil {
		t.Fatal(err)
	}
	gs, want := got.Snapshot(), in.Snapshot()
	if !gs.RecordedAt.Equal(want.RecordedAt) {
		t.Fatalf("recorded at %v, want %v", gs.RecordedAt, want.RecordedAt)
	}
	gs.RecordedAt = want.RecordedAt
	if !reflect.DeepEqual(gs, want) || len(gs.AdvisoryItemCodes) != 1 || gs.AdvisoryItemCodes[0] != "mirror" {
		t.Fatalf("Get = %+v, want %+v", gs, want)
	}
}

func inspectionAddTwice(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Inspections.Add(ctx, record(t, 1, 1, created)))
	if err := e.Inspections.Add(ctx, record(t, 1, 2, created.Add(time.Hour))); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("a second Add of the id = %v, want ErrConcurrentUpdate", err)
	}
}

func ids(is []*inspection.PreUseInspection) []string {
	out := make([]string, 0, len(is))
	for _, i := range is {
		out = append(out, i.ID().String())
	}
	return out
}

// A unit's inspections list newest first, ties on the instant broken by the id descending, only for that unit, page
// by page without a duplicate or a skip, even when a newer inspection arrives between two pages.
func inspectionListPaging(t *testing.T, e Env) {
	ctx := context.Background()
	at := created.Add(time.Hour)
	for n, when := range map[int]time.Time{1: created, 2: at, 3: at, 4: created.Add(2 * time.Hour)} {
		must(t, e.Inspections.Add(ctx, record(t, n, 1, when)))
	}
	must(t, e.Inspections.Add(ctx, record(t, 5, 2, at)))
	want := []string{inspectionID(4).String(), inspectionID(3).String(), inspectionID(2).String(), inspectionID(1).String()}
	got, err := e.Inspections.ListByUnit(ctx, repository.InspectionFilter{UnitID: unitID(1), Limit: 10})
	if err != nil || !reflect.DeepEqual(ids(got), want) {
		t.Fatalf("ListByUnit = %v, %v; want %v", ids(got), err, want)
	}
	first, _ := e.Inspections.ListByUnit(ctx, repository.InspectionFilter{UnitID: unitID(1), Limit: 2})
	must(t, e.Inspections.Add(ctx, record(t, 6, 1, created.Add(3*time.Hour))))
	last := first[len(first)-1]
	rest, _ := e.Inspections.ListByUnit(ctx, repository.InspectionFilter{UnitID: unitID(1), Limit: 10, After: &repository.InspectionAfter{RecordedAt: last.RecordedAt(), ID: last.ID()}})
	if got := append(ids(first), ids(rest)...); !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %v, want %v", got, want)
	}
	if got, _ := e.Inspections.ListByUnit(ctx, repository.InspectionFilter{UnitID: unitID(9), Limit: 10}); len(got) != 0 {
		t.Fatalf("a unit with no inspection lists %v", ids(got))
	}
}

func inspectionListInvalid(t *testing.T, e Env) {
	for _, limit := range []int{0, -3} {
		if _, err := e.Inspections.ListByUnit(context.Background(), repository.InspectionFilter{UnitID: unitID(1), Limit: limit}); !errors.Is(err, repository.ErrInvalidFilter) {
			t.Fatalf("ListByUnit with limit %d = %v, want ErrInvalidFilter", limit, err)
		}
	}
}

// The inspection port has no way to change or delete a record: its whole method set is what the contract tests.
func inspectionsAreAppendOnly(t *testing.T, _ Env) {
	typ := reflect.TypeOf((*ports.InspectionRepo)(nil)).Elem()
	var names []string
	for i := range typ.NumMethod() {
		names = append(names, typ.Method(i).Name)
	}
	if want := []string{"Add", "Get", "ListByUnit"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("ports.InspectionRepo has the methods %v, want %v: an inspection is append-only", names, want)
	}
}
