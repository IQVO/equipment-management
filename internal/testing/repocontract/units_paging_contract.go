package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

func unitCodes(us []*equipment.Unit) []string {
	out := make([]string, 0, len(us))
	for _, u := range us {
		out = append(out, u.Code().String())
	}
	return out
}

// Units list by unit code bytewise (upper case before lower case, a dot before a digit) within their site only,
// page by page without a duplicate or a skip, even when units are added between two pages: one behind the cursor is
// not seen, one ahead is.
func unitListPaging(t *testing.T, e Env) {
	ctx := context.Background()
	ty := aid(t, "cart")
	for i, code := range []string{"b-2", "RT-10", "RT-02", "a-1", "RT.1"} {
		must(t, e.Units.Save(ctx, unit(t, i+1, site, code, ty), 0))
	}
	must(t, e.Units.Save(ctx, unit(t, 20, "WH2", "AAA", ty), 0))
	got, err := e.Units.List(ctx, repository.UnitFilter{Site: site, Limit: 100})
	if want := []string{"RT-02", "RT-10", "RT.1", "a-1", "b-2"}; err != nil || !reflect.DeepEqual(unitCodes(got), want) {
		t.Fatalf("List = %v, %v; want %v", unitCodes(got), err, want)
	}
	first, _ := e.Units.List(ctx, repository.UnitFilter{Site: site, Limit: 2})
	must(t, e.Units.Save(ctx, unit(t, 21, site, "RT-03", ty), 0)) // behind the cursor "RT-10"
	must(t, e.Units.Save(ctx, unit(t, 22, site, "a-2", ty), 0))   // ahead of it
	second, _ := e.Units.List(ctx, repository.UnitFilter{Site: site, Limit: 2, After: first[len(first)-1].Code()})
	third, _ := e.Units.List(ctx, repository.UnitFilter{Site: site, Limit: 10, After: second[len(second)-1].Code()})
	want := []string{"RT-02", "RT-10", "RT.1", "a-1", "a-2", "b-2"}
	if got := append(append(unitCodes(first), unitCodes(second)...), unitCodes(third)...); !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %v, want %v", got, want)
	}
}

func unitListFilters(t *testing.T, e Env) {
	ctx := context.Background()
	cart, lift := aid(t, "cart"), truck(t, "reach-truck")
	broken := unit(t, 3, site, "C-02", cart)
	must(t, broken.TakeOutOfService(created, equipment.ReasonDamage))
	for _, u := range []*equipment.Unit{unit(t, 1, site, "C-01", cart), unit(t, 2, site, "RT-01", lift), broken} {
		must(t, e.Units.Save(ctx, u, 0))
	}
	for name, c := range map[string]struct {
		f    repository.UnitFilter
		want []string
	}{
		"by type":               {repository.UnitFilter{Site: site, TypeCode: "cart", Limit: 10}, []string{"C-01", "C-02"}},
		"by status":             {repository.UnitFilter{Site: site, Status: equipment.StatusOutOfService, Limit: 10}, []string{"C-02"}},
		"by type and status":    {repository.UnitFilter{Site: site, TypeCode: "reach-truck", Status: equipment.StatusOutOfService, Limit: 10}, []string{}},
		"another site is empty": {repository.UnitFilter{Site: "WH2", Limit: 10}, []string{}},
	} {
		got, err := e.Units.List(ctx, c.f)
		if err != nil || !reflect.DeepEqual(unitCodes(got), c.want) {
			t.Fatalf("%s: List = %v, %v; want %v", name, unitCodes(got), err, c.want)
		}
	}
}

func unitListInvalid(t *testing.T, e Env) {
	for name, f := range map[string]repository.UnitFilter{
		"no limit": {Site: site}, "negative limit": {Site: site, Limit: -1}, "no site": {Limit: 10},
	} {
		if _, err := e.Units.List(context.Background(), f); !errors.Is(err, repository.ErrInvalidFilter) {
			t.Fatalf("%s: List = %v, want ErrInvalidFilter", name, err)
		}
	}
}
