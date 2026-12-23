package repocontract

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

const writers = 8

// RunConcurrencyContract runs the cases that need writers racing: one winner per key, locked updates serialised,
// stale updates refused. A lookup followed by an insert, or a lock that takes no row lock, passes every
// single-threaded case and fails these.
func RunConcurrencyContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"concurrent-same-type-code": concurrentTypeCode, "concurrent-same-unit-key": concurrentUnitKey,
		"concurrent-locked-updates": concurrentLockedUpdates, "concurrent-stale-updates": concurrentStaleUpdates,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

// race runs fn on n goroutines released together and returns what each returned. fn must not call t.Fatal: it runs
// off the test goroutine.
func race(n int, fn func(i int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn(i)
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// countWinners fails on any loser that is not refused with want and returns how many succeeded.
func countWinners(t *testing.T, errs []error, want error) int {
	t.Helper()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, want):
			t.Fatalf("a losing writer got %v, want %v", err, want)
		}
	}
	return won
}

// Writers racing to define one type code: exactly one wins, the rest get ErrConcurrentUpdate.
func concurrentTypeCode(t *testing.T, e Env) {
	ctx := context.Background()
	types := make([]*equipment.Type, writers)
	for i := range types {
		types[i] = aid(t, "cart")
	}
	errs := race(writers, func(i int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error { return e.Types.Save(ctx, types[i], 0) })
	})
	if won := countWinners(t, errs, repository.ErrConcurrentUpdate); won != 1 {
		t.Fatalf("%d writers won, want exactly 1", won)
	}
}

// Writers racing to register units on one natural key: exactly one wins, the rest get ErrUnitAlreadyRegistered, and
// one row remains.
func concurrentUnitKey(t *testing.T, e Env) {
	ctx := context.Background()
	ty := aid(t, "cart")
	units := make([]*equipment.Unit, writers)
	for i := range units {
		units[i] = unit(t, i+1, site, "C-01", ty)
	}
	errs := race(writers, func(i int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error { return e.Units.Save(ctx, units[i], 0) })
	})
	if won := countWinners(t, errs, repository.ErrUnitAlreadyRegistered); won != 1 {
		t.Fatalf("%d writers won, want exactly 1", won)
	}
	if got, err := e.Units.List(ctx, repository.UnitFilter{Site: site, Limit: 100}); err != nil || len(got) != 1 {
		t.Fatalf("%d rows remain (%v), want 1", len(got), err)
	}
}

// Writers that load the unit with GetByKeyForUpdate inside a unit of work are serialised: none is refused and each
// sees the version the one before it saved.
func concurrentLockedUpdates(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Units.Save(ctx, unit(t, 1, site, "C-01", aid(t, "cart")), 0))
	const n = 6
	errs := race(n, func(i int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error {
			u, err := e.Units.GetByKeyForUpdate(ctx, site, "C-01")
			if err != nil {
				return err
			}
			loaded := int64(u.Version())
			if err := u.RecordPass(created.Add(time.Duration(i) * time.Minute)); err != nil {
				return err
			}
			return e.Units.Save(ctx, u, loaded)
		})
	})
	for _, err := range errs {
		if err != nil {
			t.Fatalf("a locked update was refused: %v", err)
		}
	}
	if got, err := e.Units.Get(ctx, unitID(1)); err != nil || got.Version() != n+1 {
		t.Fatalf("final unit = %+v, %v; want version %d", got, err, n+1)
	}
}

// Writers that all loaded version 1 and then save: one wins, the others get ErrConcurrentUpdate.
func concurrentStaleUpdates(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Units.Save(ctx, unit(t, 1, site, "C-01", aid(t, "cart")), 0))
	loaded := make([]*equipment.Unit, writers)
	for i := range loaded {
		u, err := e.Units.Get(ctx, unitID(1))
		must(t, err)
		must(t, u.RecordPass(created.Add(time.Duration(i)*time.Minute)))
		loaded[i] = u
	}
	errs := race(writers, func(i int) error { return e.Units.Save(ctx, loaded[i], 1) })
	if won := countWinners(t, errs, repository.ErrConcurrentUpdate); won != 1 {
		t.Fatalf("%d writers won, want exactly 1", won)
	}
}
