package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

// RunUnitOfWorkContract runs the contract of ports.UnitOfWork and ports.EventSink.
func RunUnitOfWorkContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"uow-commit": uowCommit, "uow-rollback": uowRollback, "uow-rollback-after-refused-save": uowRollbackAfterRefusedSave,
		"uow-rollback-keeps-earlier-commits": rollbackKeepsEarlierCommits, "uow-panic-rolls-back": uowPanicRollsBack,
		"uow-nested-units-share-one-outcome": uowNested, "events-none": eventsNone, "events-keep-their-order": eventsKeepTheirOrder,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

// saveWithEvents stores the type and a unit of it and appends the events both raised, as a command does.
func saveWithEvents(ctx context.Context, e Env, ty *equipment.Type, u *equipment.Unit) error {
	if err := e.Types.Save(ctx, ty, 0); err != nil {
		return err
	}
	if err := e.Events.Append(ctx, eventsOf(ty.PullEvents())...); err != nil {
		return err
	}
	if err := e.Units.Save(ctx, u, 0); err != nil {
		return err
	}
	return e.Events.Append(ctx, eventsOf(u.PullEvents())...)
}

func eventsOf(evs []equipment.Event) []ports.Event {
	out := make([]ports.Event, len(evs))
	for i, ev := range evs {
		out[i] = ev
	}
	return out
}

func scenario(t *testing.T) (*equipment.Type, *equipment.Unit) {
	t.Helper()
	ty := aid(t, "cart")
	return ty, unit(t, 1, site, "C-01", ty)
}

func assertNothingKept(t *testing.T, e Env) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.Types.Get(ctx, "cart"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a rolled-back type must not exist: %v", err)
	}
	if _, err := e.Units.Get(ctx, unitID(1)); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a rolled-back unit must not exist: %v", err)
	}
	if _, err := e.Units.GetByKey(ctx, site, "C-01"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a rolled-back unit still holds its natural key: %v", err)
	}
	if got := e.Recorded(t); len(got) != 0 {
		t.Fatalf("a rolled-back unit of work recorded events: %v", got)
	}
}

// A unit of work that returns nil commits everything it did, events included, in order.
func uowCommit(t *testing.T, e Env) {
	ctx := context.Background()
	ty, u := scenario(t)
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error { return saveWithEvents(ctx, e, ty, u) }))
	if _, err := e.Types.Get(ctx, "cart"); err != nil {
		t.Fatalf("the committed type: %v", err)
	}
	if _, err := e.Units.Get(ctx, unitID(1)); err != nil {
		t.Fatalf("the committed unit: %v", err)
	}
	if got := e.Recorded(t); !reflect.DeepEqual(got, []string{"TypeDefined", "UnitRegistered"}) {
		t.Fatalf("recorded events = %v", got)
	}
}

// A unit of work that fails leaves no saved row and no event, and returns the error unchanged.
func uowRollback(t *testing.T, e Env) {
	ty, u := scenario(t)
	boom := errors.New("boom")
	err := e.UoW.Do(context.Background(), func(ctx context.Context) error {
		must(t, saveWithEvents(ctx, e, ty, u))
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Do = %v, want the error fn returned", err)
	}
	assertNothingKept(t, e)
}

// A save the repository refuses inside the unit of work takes the rows saved before it down too.
func uowRollbackAfterRefusedSave(t *testing.T, e Env) {
	ty, u := scenario(t)
	clash := unit(t, 2, site, "C-01", ty)
	err := e.UoW.Do(context.Background(), func(ctx context.Context) error {
		if err := saveWithEvents(ctx, e, ty, u); err != nil {
			return err
		}
		return e.Units.Save(ctx, clash, 0)
	})
	if !errors.Is(err, repository.ErrUnitAlreadyRegistered) {
		t.Fatalf("Do = %v, want ErrUnitAlreadyRegistered", err)
	}
	assertNothingKept(t, e)
}

// A unit of work that fails leaves what earlier units committed: the rollback undoes its own rows and events only.
func rollbackKeepsEarlierCommits(t *testing.T, e Env) {
	ctx := context.Background()
	ty, u := scenario(t)
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error { return saveWithEvents(ctx, e, ty, u) }))
	later := unit(t, 2, site, "C-02", ty)
	failed := e.UoW.Do(ctx, func(ctx context.Context) error {
		must(t, e.Units.Save(ctx, later, 0))
		must(t, e.Events.Append(ctx, eventsOf(later.PullEvents())...))
		return errors.New("boom")
	})
	if failed == nil {
		t.Fatal("the failing unit of work reported success")
	}
	if _, err := e.Units.Get(ctx, unitID(1)); err != nil {
		t.Fatalf("a rollback removed an earlier unit: %v", err)
	}
	if _, err := e.Units.Get(ctx, unitID(2)); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("the rolled-back unit must not exist: %v", err)
	}
	if got := e.Recorded(t); !reflect.DeepEqual(got, []string{"TypeDefined", "UnitRegistered"}) {
		t.Fatalf("recorded after a rollback = %v", got)
	}
}

// A function that panics inside the unit of work rolls it back and the panic goes on to the caller; the unit of
// work stays usable afterwards.
func uowPanicRollsBack(t *testing.T, e Env) {
	ctx := context.Background()
	ty, u := scenario(t)
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Fatalf("recovered %v, want the panic of the function to reach the caller", r)
			}
		}()
		_ = e.UoW.Do(ctx, func(ctx context.Context) error {
			must(t, saveWithEvents(ctx, e, ty, u))
			panic("boom")
		})
	}()
	assertNothingKept(t, e)
	ty, u = scenario(t)
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error { return saveWithEvents(ctx, e, ty, u) }))
}

// A unit of work inside a unit of work joins it: the outer failure takes the inner work down.
func uowNested(t *testing.T, e Env) {
	ctx := context.Background()
	ty, u := scenario(t)
	boom := errors.New("boom")
	err := e.UoW.Do(ctx, func(ctx context.Context) error {
		if err := e.UoW.Do(ctx, func(ctx context.Context) error { return saveWithEvents(ctx, e, ty, u) }); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Do = %v", err)
	}
	assertNothingKept(t, e)
}

// Appending no event is not an error and records nothing.
func eventsNone(t *testing.T, e Env) {
	must(t, e.Events.Append(context.Background()))
	if got := e.Recorded(t); len(got) != 0 {
		t.Fatalf("recorded = %v", got)
	}
}

// Events come back in the order they were appended, within one call and across calls.
func eventsKeepTheirOrder(t *testing.T, e Env) {
	ctx := context.Background()
	ty, u := scenario(t)
	must(t, u.TakeOutOfService(created, equipment.ReasonRepair))
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error {
		must(t, e.Events.Append(ctx, eventsOf(u.PullEvents())...))
		return e.Events.Append(ctx, eventsOf(ty.PullEvents())...)
	}))
	want := []string{"UnitRegistered", "AvailabilityChanged", "TypeDefined"}
	if got := e.Recorded(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("recorded = %v, want %v", got, want)
	}
}
