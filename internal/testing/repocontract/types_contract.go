package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// RunTypeRepoContract runs the contract of ports.TypeRepo.
func RunTypeRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"types-miss-is-not-found": typeMiss, "types-round-trip": typeRoundTrip, "types-insert-twice": typeInsertTwice,
		"types-version-guard": typeVersionGuard, "types-list-order-and-paging": typeListPaging, "types-list-filter": typeListFilter,
		"types-list-invalid-limit": typeListInvalid, "types-pending-events-are-not-saved": typeEventsNotSaved,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func typeMiss(t *testing.T, e Env) {
	ctx := context.Background()
	for name, get := range map[string]func(context.Context, shared.TypeCode) (*equipment.Type, error){
		"Get": e.Types.Get, "GetForUpdate": e.Types.GetForUpdate, "GetForShare": e.Types.GetForShare,
	} {
		if _, err := get(ctx, "nope"); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("%s of a missing type = %v, want ErrNotFound", name, err)
		}
	}
}

// A saved type comes back equal in every field, through every getter, and a stored limit of zero stays absent.
func typeRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	for _, ty := range []*equipment.Type{truck(t, "reach-truck"), aid(t, "picking-cart")} {
		must(t, e.Types.Save(ctx, ty, 0))
		for name, get := range map[string]func(context.Context, shared.TypeCode) (*equipment.Type, error){
			"Get": e.Types.Get, "GetForUpdate": e.Types.GetForUpdate, "GetForShare": e.Types.GetForShare,
		} {
			got, err := get(ctx, ty.Code())
			if err != nil || !reflect.DeepEqual(got.Snapshot(), ty.Snapshot()) {
				t.Fatalf("%s(%s) = %+v, %v; want %+v", name, ty.Code(), got, err, ty.Snapshot())
			}
		}
	}
}

func typeInsertTwice(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Types.Save(ctx, aid(t, "picking-cart"), 0))
	if err := e.Types.Save(ctx, aid(t, "picking-cart"), 0); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("a second insert = %v, want ErrConcurrentUpdate", err)
	}
}

// An update is applied only over the version the caller loaded; a stale or unknown expectation is refused and
// leaves the stored type as it was.
func typeVersionGuard(t *testing.T, e Env) {
	ctx := context.Background()
	ty := aid(t, "picking-cart")
	must(t, e.Types.Save(ctx, ty, 0))
	def := ty.Definition()
	def.Name = "Renamed cart"
	must(t, ty.Redefine(created, def, false))
	if err := e.Types.Save(ctx, ty, 5); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("Save over a stale version = %v, want ErrConcurrentUpdate", err)
	}
	if got, _ := e.Types.Get(ctx, "picking-cart"); got.Version() != 1 || got.Name() != "Aid picking-cart" {
		t.Fatalf("a refused save changed the type: %+v", got.Snapshot())
	}
	must(t, e.Types.Save(ctx, ty, 1))
	if got, _ := e.Types.Get(ctx, "picking-cart"); got.Version() != 2 || got.Name() != "Renamed cart" {
		t.Fatalf("the update is not stored: %+v", got.Snapshot())
	}
	if err := e.Types.Save(ctx, ty, 1); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("the same expectation twice = %v, want ErrConcurrentUpdate", err)
	}
	if err := e.Types.Save(ctx, aid(t, "other"), 1); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an update of a type that does not exist = %v, want ErrConcurrentUpdate", err)
	}
}

func codes(ts []*equipment.Type) []string {
	out := make([]string, 0, len(ts))
	for _, ty := range ts {
		out = append(out, ty.Code().String())
	}
	return out
}

// Types list by code bytewise (a hyphen sorts before a digit, a digit before a letter), page by page without a
// duplicate or a skip, even when types are added between two pages: one behind the cursor is not seen, one ahead is.
func typeListPaging(t *testing.T, e Env) {
	ctx := context.Background()
	all := []string{"a1", "a-cart", "b-cart", "0-first", "z"}
	for _, c := range all {
		must(t, e.Types.Save(ctx, aid(t, c), 0))
	}
	want := []string{"0-first", "a-cart", "a1", "b-cart", "z"}
	got, err := e.Types.List(ctx, repository.TypeFilter{Limit: 100})
	if err != nil || !reflect.DeepEqual(codes(got), want) {
		t.Fatalf("List = %v, %v; want %v", codes(got), err, want)
	}
	first, _ := e.Types.List(ctx, repository.TypeFilter{Limit: 2})
	must(t, e.Types.Save(ctx, aid(t, "a-behind"), 0)) // sorts before the cursor "a-cart": not part of the later pages
	must(t, e.Types.Save(ctx, aid(t, "a-d"), 0))      // sorts after it: part of them
	second, _ := e.Types.List(ctx, repository.TypeFilter{Limit: 2, After: first[len(first)-1].Code()})
	third, _ := e.Types.List(ctx, repository.TypeFilter{Limit: 10, After: second[len(second)-1].Code()})
	if got := append(append(codes(first), codes(second)...), codes(third)...); !reflect.DeepEqual(got, []string{"0-first", "a-cart", "a-d", "a1", "b-cart", "z"}) {
		t.Fatalf("pages = %v", got)
	}
}

func typeListFilter(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Types.Save(ctx, aid(t, "cart"), 0))
	must(t, e.Types.Save(ctx, truck(t, "reach-truck"), 0))
	for class, want := range map[equipment.Class][]string{
		equipment.ClassPoweredTruck: {"reach-truck"}, equipment.ClassMobileAid: {"cart"}, equipment.ClassDevice: {},
	} {
		got, err := e.Types.List(ctx, repository.TypeFilter{Class: class, Limit: 10})
		if err != nil || !reflect.DeepEqual(codes(got), want) {
			t.Fatalf("List(%s) = %v, %v; want %v", class, codes(got), err, want)
		}
	}
}

func typeListInvalid(t *testing.T, e Env) {
	for _, limit := range []int{0, -1} {
		if _, err := e.Types.List(context.Background(), repository.TypeFilter{Limit: limit}); !errors.Is(err, repository.ErrInvalidFilter) {
			t.Fatalf("List with limit %d = %v, want ErrInvalidFilter", limit, err)
		}
	}
}

// Saving a type does not save the events it raised, and a type read back has none pending.
func typeEventsNotSaved(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Types.Save(ctx, aid(t, "cart"), 0))
	got, _ := e.Types.Get(ctx, "cart")
	if events := got.PullEvents(); events != nil {
		t.Fatalf("a type read back has pending events: %v", events)
	}
	if recorded := e.Recorded(t); len(recorded) != 0 {
		t.Fatalf("Save recorded events: %v", recorded)
	}
}
