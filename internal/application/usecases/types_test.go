package usecases_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func TestDefineTypeStoresItAndRaisesTypeDefined(t *testing.T) {
	f := newFixture(t)
	f.must(func() error { _, err := f.svc.PublishTemplate(context.Background(), checklist(1)); return err }())
	f.events()
	got, err := f.svc.DefineType(context.Background(), truckInput(1))
	if err != nil {
		t.Fatal(err)
	}
	want := views.TypeView{
		Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:LIFT_HIGH", "equip:reach-truck", "hu:pallet"},
		Limits:               views.LimitsView{MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1},
		LicenceQualification: "reach-truck", RequiresPreUseCheck: true, ChecklistTemplateID: "pre-use", ChecklistTemplateVersion: 1, Version: 1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("view = %+v, want %+v (capabilities sorted, with equip:<code>)", got, want)
	}
	sameStrings(t, "events", f.events(), []string{"TypeDefined"})
	again, err := f.svc.GetType(context.Background(), "reach-truck")
	if err != nil || !reflect.DeepEqual(again, got) {
		t.Fatalf("GetType = %+v, %v; want %+v", again, err, got)
	}
}

func TestDefineTypeTwiceIsRefusedAndRaisesNothing(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.DefineType(context.Background(), cartInput())
	f.must(err)
	f.events()
	_, err = f.svc.DefineType(context.Background(), cartInput())
	isErr(t, "second definition", err, usecases.ErrTypeAlreadyDefined)
	wantSlug(t, "second definition", err, "type-already-defined")
	sameStrings(t, "events", f.events(), nil)
}

func TestDefineTypeRefusals(t *testing.T) {
	f := newFixture(t)
	f.must(func() error { _, err := f.svc.PublishTemplate(context.Background(), checklist(1)); return err }())
	for _, c := range []struct {
		name string
		edit func(*usecases.TypeInput)
		slug string
		is   error
	}{
		{"bad code", func(in *usecases.TypeInput) { in.Code = "Reach Truck" }, "invalid-type", shared.ErrInvalidTypeCode},
		{"bad class", func(in *usecases.TypeInput) { in.Class = "FORKLIFT" }, "invalid-type", equipment.ErrInvalidType},
		{"empty name", func(in *usecases.TypeInput) { in.Name = "  " }, "invalid-type", equipment.ErrInvalidType},
		{"truck with no licence", func(in *usecases.TypeInput) { in.LicenceQualification = "" }, "invalid-type", equipment.ErrInvalidType},
		{"capability of another type", func(in *usecases.TypeInput) { in.Capabilities = []string{"equip:cart"} }, "invalid-capability", equipment.ErrInvalidCapabilities},
		{"malformed capability", func(in *usecases.TypeInput) { in.Capabilities = []string{"skill:pick"} }, "invalid-capability", equipment.ErrInvalidCapabilities},
		{"load limit too high", func(in *usecases.TypeInput) { in.MaxLoadKg = 100001 }, "invalid-limits", equipment.ErrInvalidLimits},
		{"checklist not published", func(in *usecases.TypeInput) { in.ChecklistTemplateVersion = 2 }, "unknown-template", usecases.ErrUnknownTemplate},
		{"checklist of another id", func(in *usecases.TypeInput) { in.ChecklistTemplateID = "other" }, "unknown-template", usecases.ErrUnknownTemplate},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := truckInput(1)
			c.edit(&in)
			_, err := f.svc.DefineType(context.Background(), in)
			isErr(t, c.name, err, c.is)
			wantSlug(t, c.name, err, c.slug)
		})
	}
	sameStrings(t, "events after refusals", f.events(), nil)
	if page, err := f.svc.ListTypes(context.Background(), usecases.ListTypesQuery{}); err != nil || len(page.Items) != 0 {
		t.Fatalf("a refused definition stored a type: %+v, %v", page, err)
	}
}

func TestRedefineTypeRaisesTheVersionAndTheEvent(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	_, err := f.svc.PublishTemplate(context.Background(), checklist(2))
	f.must(err)
	f.events()
	in := truckInput(2)
	in.Name = "Reach truck, narrow aisle"
	got, err := f.svc.RedefineType(context.Background(), in, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.Name != "Reach truck, narrow aisle" || got.ChecklistTemplateVersion != 2 {
		t.Fatalf("view = %+v", got)
	}
	sameStrings(t, "events", f.events(), []string{"TypeDefined"})
}

func TestRedefineTypeRefusals(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.events()
	same := truckInput(1)
	renamed := truckInput(1)
	renamed.Name = "Renamed"
	asAid := cartInput()
	asAid.Code = "reach-truck"
	for _, c := range []struct {
		name    string
		in      usecases.TypeInput
		version int64
		is      error
		slug    string
	}{
		{"unknown type", func() usecases.TypeInput { in := cartInput(); return in }(), 1, ports.ErrNotFound, "not-found"},
		{"stale version", renamed, 5, repository.ErrConcurrentUpdate, "concurrent-update"},
		{"no version", renamed, 0, repository.ErrConcurrentUpdate, "concurrent-update"},
		{"nothing changes", same, 1, equipment.ErrNoChange, "no-change"},
		{"invalid definition", func() usecases.TypeInput { in := truckInput(1); in.LicenceQualification = ""; return in }(), 1, equipment.ErrInvalidType, "invalid-type"},
		{"checklist not published", truckInput(9), 1, usecases.ErrUnknownTemplate, "unknown-template"},
	} {
		_, err := f.svc.RedefineType(context.Background(), c.in, c.version)
		isErr(t, c.name, err, c.is)
		wantSlug(t, c.name, err, c.slug)
	}
	sameStrings(t, "events after refusals", f.events(), nil)
	if got, _ := f.svc.GetType(context.Background(), "reach-truck"); got.Version != 1 || got.Name != "Reach truck" {
		t.Fatalf("a refused redefinition changed the type: %+v", got)
	}
}

// The class of a type cannot change once it has a unit, whatever the site, and can until then.
func TestRedefineTypeClassWhileItHasUnits(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, err := f.svc.DefineType(ctx, cartInput())
	f.must(err)
	asDevice := cartInput()
	asDevice.Class = "DEVICE"
	if got, err := f.svc.RedefineType(ctx, asDevice, 1); err != nil || got.Class != "DEVICE" || got.Version != 2 {
		t.Fatalf("class change with no units = %+v, %v", got, err)
	}
	f.register("C-01", "picking-cart")
	back := cartInput()
	_, err = f.svc.RedefineType(ctx, back, 2)
	isErr(t, "class change with a unit", err, equipment.ErrTypeHasUnits)
	wantSlug(t, "class change with a unit", err, "type-has-units")
	renamed := asDevice
	renamed.Name = "Cart device"
	if got, err := f.svc.RedefineType(ctx, renamed, 2); err != nil || got.Version != 3 {
		t.Fatalf("a rename with units = %+v, %v", got, err)
	}
}

func TestGetTypeMissAndBadCode(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.GetType(context.Background(), "nope")
	isErr(t, "miss", err, ports.ErrNotFound)
	wantSlug(t, "miss", err, "not-found")
	_, err = f.svc.GetType(context.Background(), "Not A Code")
	isErr(t, "bad code", err, shared.ErrInvalidTypeCode)
	wantSlug(t, "bad code", err, "invalid-type")
}

func TestListTypesPagesByCodeAndFiltersByClass(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, code := range []string{"c", "a", "d", "b", "e"} {
		in := cartInput()
		in.Code, in.Name = code, "Cart "+code
		_, err := f.svc.DefineType(ctx, in)
		f.must(err)
	}
	f.withTruckType()
	var codes []string
	cursor := ""
	for pages := 0; ; pages++ {
		page, err := f.svc.ListTypes(ctx, usecases.ListTypesQuery{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) > 2 || pages > 5 {
			t.Fatalf("page %d holds %d items", pages, len(page.Items))
		}
		for _, v := range page.Items {
			codes = append(codes, v.Code)
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if want := []string{"a", "b", "c", "d", "e", "reach-truck"}; !reflect.DeepEqual(codes, want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
	trucks, err := f.svc.ListTypes(ctx, usecases.ListTypesQuery{Class: "POWERED_TRUCK"})
	if err != nil || len(trucks.Items) != 1 || trucks.NextCursor != "" {
		t.Fatalf("trucks = %+v, %v", trucks, err)
	}
	// The default page is the whole of a small list, and an exact fit leaves no next cursor.
	exact, err := f.svc.ListTypes(ctx, usecases.ListTypesQuery{Limit: 6})
	if err != nil || len(exact.Items) != 6 || exact.NextCursor != "" {
		t.Fatalf("exact page = %d items, cursor %q, %v", len(exact.Items), exact.NextCursor, err)
	}
}

func TestListQueriesAreValidatedBeforeAnyWork(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for name, q := range map[string]usecases.ListTypesQuery{
		"negative limit": {Limit: -1}, "huge limit": {Limit: 501}, "garbage cursor": {Cursor: "%%%"}, "unknown class": {Class: "FORKLIFT"},
	} {
		_, err := f.svc.ListTypes(ctx, q)
		isErr(t, name, err, usecases.ErrInvalidQuery)
		wantSlug(t, name, err, "invalid-query")
	}
}

// A token that decodes but holds what the list never puts in a cursor is refused like any other.
func TestCursorsOfOtherShapesAreRefused(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"types, not a code": func() error {
			_, err := f.svc.ListTypes(ctx, usecases.ListTypesQuery{Cursor: paging.Encode("Not A Code")})
			return err
		},
		"types, two parts": func() error {
			_, err := f.svc.ListTypes(ctx, usecases.ListTypesQuery{Cursor: paging.Encode("a", "b")})
			return err
		},
		"units, not a code": func() error {
			_, err := f.svc.ListUnits(ctx, usecases.ListUnitsQuery{Site: site, Cursor: paging.Encode("-x")})
			return err
		},
		"inspections, not a time": func() error {
			return f.listInspections(paging.Encode("yesterday", "0194f3c2-7b1a-7c3e-9a5d-000000000001"))
		},
		"inspections, not an id": func() error { return f.listInspections(paging.Encode("2026-12-22T08:00:00Z", "nope")) },
		"inspections, one part":  func() error { return f.listInspections(paging.Encode("2026-12-22T08:00:00Z")) },
	} {
		isErr(t, name, call(), usecases.ErrInvalidQuery)
	}
	if err := f.listInspections(paging.Encode("2026-12-22T08:00:00Z", "0194f3c2-7b1a-7c3e-9a5d-000000000001")); err != nil {
		t.Fatalf("a well-formed inspection cursor: %v", err)
	}
	if _, err := f.svc.GetTemplate(ctx, "Not An Id", 1); err == nil || slug(err) != "invalid-template" {
		t.Fatalf("GetTemplate with a bad id = %v", err)
	}
}

func (f *fixture) listInspections(cursor string) error {
	_, err := f.svc.ListInspections(context.Background(), usecases.ListInspectionsQuery{Site: site, UnitCode: "RT-01", Cursor: cursor})
	return err
}
