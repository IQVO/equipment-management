//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// lockWorld is a seeded world and its repositories, for the tests that take locks by hand.
type lockWorld struct {
	*world
	types    ports.TypeRepo
	units    ports.UnitRepo
	sessions ports.SessionRepo
	licences ports.LicenceRepo
	uow      ports.UnitOfWork
	rt01     shared.UnitID
	rt02     shared.UnitID
}

func newLockWorld(t *testing.T) *lockWorld {
	t.Helper()
	w := newWorld(t)
	w.seed()
	l := &lockWorld{
		world: w, types: postgres.NewTypeRepo(w.pool), units: postgres.NewUnitRepo(w.pool), sessions: postgres.NewSessionRepo(w.pool),
		licences: postgres.NewLicenceRepo(w.pool), uow: watched(t, w.pool),
	}
	ctx := context.Background()
	u1, err := l.units.GetByKey(ctx, siteWH1, "RT-01")
	w.must(err)
	u2, err := l.units.GetByKey(ctx, siteWH1, "RT-02")
	w.must(err)
	l.rt01, l.rt02 = u1.ID(), u2.ID()
	return l
}

// steps runs the steps in order and stops at the first error.
func steps(list ...func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		for _, s := range list {
			if err := s(ctx); err != nil {
				return err
			}
		}
		return nil
	}
}

// locks are the locking reads of a lock world as functions of a context.
type locks struct {
	licence, typ, session func(context.Context) error
	unit                  func(shared.UnitID) func(context.Context) error
}

func (l *lockWorld) locks() locks {
	return locks{
		licence: func(ctx context.Context) error {
			_, err := l.licences.GetForShare(ctx, "A-1", "reach-truck")
			return err
		},
		typ:     func(ctx context.Context) error { _, err := l.types.GetForShare(ctx, "cart"); return err },
		session: func(ctx context.Context) error { _, err := l.sessions.ActiveByUnitForUpdate(ctx, l.rt02); return err },
		unit: func(id shared.UnitID) func(context.Context) error {
			return func(ctx context.Context) error { _, err := l.units.GetForUpdate(ctx, id); return err }
		},
	}
}

// The adapter refuses a locking read that is out of the order of ADR 0004 — licence copy, unit, session, rows of one
// kind in ascending key — before it waits for anything, and the unit of work that asked rolls back.
func TestTheAdapterRefusesALockOutOfTheOrderOfTheDesign(t *testing.T) {
	l := newLockWorld(t)
	k := l.locks()
	for _, c := range []struct {
		name    string
		fn      func(context.Context) error
		refused bool
	}{
		{"licence, unit, session", steps(k.licence, k.unit(l.rt02), k.session), false},
		{"type, then a unit", steps(k.typ, k.unit(l.rt01)), false},
		{"units in ascending id", steps(k.unit(l.rt01), k.unit(l.rt02)), false},
		{"the same unit twice", steps(k.unit(l.rt01), k.unit(l.rt01)), false},
		{"unit, then licence", steps(k.unit(l.rt01), k.licence), true},
		{"session, then unit", steps(k.unit(l.rt02), k.session, k.unit(l.rt02)), true},
		{"session, then licence", steps(k.unit(l.rt02), k.session, k.licence), true},
		{"unit, then type", steps(k.unit(l.rt01), k.typ), true},
		{"units in descending id", steps(k.unit(l.rt02), k.unit(l.rt01)), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := l.uow.Do(context.Background(), c.fn)
			if got := errors.Is(err, postgres.ErrLockOrder); got != c.refused || (!c.refused && err != nil) {
				t.Fatalf("Do = %v; want the lock-order refusal: %v", err, c.refused)
			}
		})
	}
}

// Outside a unit of work every order is allowed, a nested unit of work shares the record of its parent, and the
// unit of work that was refused is rolled back whole.
func TestTheLockOrderRecordBelongsToTheUnitOfWork(t *testing.T) {
	l := newLockWorld(t)
	k := l.locks()
	ctx := context.Background()
	t.Run("outside a unit of work", func(t *testing.T) {
		if err := steps(k.unit(l.rt02), k.licence, k.unit(l.rt01), k.typ)(ctx); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a nested unit of work", func(t *testing.T) {
		err := l.uow.Do(ctx, func(ctx context.Context) error {
			if err := k.unit(l.rt01)(ctx); err != nil {
				return err
			}
			return l.uow.Do(ctx, k.licence)
		})
		if !errors.Is(err, postgres.ErrLockOrder) {
			t.Fatalf("Do = %v, want the lock-order refusal", err)
		}
	})
	t.Run("the refused unit of work is rolled back", func(t *testing.T) {
		err := l.uow.Do(ctx, func(ctx context.Context) error {
			if err := l.sink.Append(ctx, ev("Refused")); err != nil {
				return err
			}
			return steps(k.unit(l.rt01), k.licence)(ctx)
		})
		if !errors.Is(err, postgres.ErrLockOrder) {
			t.Fatalf("Do = %v", err)
		}
		for _, name := range l.sink.names(t) {
			if name == "Refused" {
				t.Fatal("an event appended before the refusal was kept")
			}
		}
	})
}

type ev string

func (e ev) EventName() string { return string(e) }

// held runs first inside a unit of work and keeps that unit open; it then runs second inside another unit of work.
// It reports whether second finished while first was still open, and finishes both. A command that must wait for
// another needs a lock the other holds; one that does not wait finishes at once.
func held(t *testing.T, l *lockWorld, first, second func(context.Context) error) (secondWaited bool) {
	t.Helper()
	ctx := context.Background()
	holding, release, firstDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		firstDone <- l.uow.Do(ctx, func(ctx context.Context) error {
			if err := first(ctx); err != nil {
				return err
			}
			close(holding)
			<-release
			return nil
		})
	}()
	select {
	case <-holding:
	case err := <-firstDone:
		t.Fatalf("the first command failed before it held its lock: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the first command never held its lock")
	}
	secondDone := make(chan error, 1)
	go func() { secondDone <- l.uow.Do(ctx, second) }()
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("the second command: %v", err)
		}
		close(release)
		if err := <-firstDone; err != nil {
			t.Fatalf("the first command: %v", err)
		}
		return false
	case <-time.After(500 * time.Millisecond):
	}
	waitForLockWait(t, l.world)
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("the first command: %v", err)
	}
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("the second command: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the second command never got its lock after the first ended")
	}
	return true
}

// The locks mean what ADR 0008 says they mean: a share lock lets another share lock in and keeps an update out,
// an update lock keeps both out, a plain read waits for nothing.
func TestShareAndUpdateLocksKeepOthersOutAsTheDesignAssumes(t *testing.T) {
	l := newLockWorld(t)
	licenceShare := func(ctx context.Context) error {
		_, err := l.licences.GetForShare(ctx, "A-1", "reach-truck")
		return err
	}
	licenceUpdate := func(ctx context.Context) error {
		_, err := l.licences.GetForUpdate(ctx, "A-1", "reach-truck")
		return err
	}
	licencePlain := func(ctx context.Context) error { _, err := l.licences.Get(ctx, "A-1", "reach-truck"); return err }
	typeShare := func(ctx context.Context) error { _, err := l.types.GetForShare(ctx, "reach-truck"); return err }
	typeUpdate := func(ctx context.Context) error { _, err := l.types.GetForUpdate(ctx, "reach-truck"); return err }
	typePlain := func(ctx context.Context) error { _, err := l.types.Get(ctx, "reach-truck"); return err }
	unitUpdate := func(ctx context.Context) error { _, err := l.units.GetForUpdate(ctx, l.rt01); return err }
	unitPlain := func(ctx context.Context) error { _, err := l.units.Get(ctx, l.rt01); return err }
	sessionUpdate := func(ctx context.Context) error { _, err := l.sessions.ActiveByUnitForUpdate(ctx, l.rt02); return err }
	sessionPlain := func(ctx context.Context) error { _, err := l.sessions.ActiveByUnit(ctx, l.rt02); return err }
	for _, c := range []struct {
		name          string
		first, second func(context.Context) error
		waits         bool
	}{
		{"licence: share then share", licenceShare, licenceShare, false},
		{"licence: share then update", licenceShare, licenceUpdate, true},
		{"licence: update then share", licenceUpdate, licenceShare, true},
		{"licence: update then update", licenceUpdate, licenceUpdate, true},
		{"licence: update then plain", licenceUpdate, licencePlain, false},
		{"type: share then share", typeShare, typeShare, false},
		{"type: share then update", typeShare, typeUpdate, true},
		{"type: update then share", typeUpdate, typeShare, true},
		{"type: update then plain", typeUpdate, typePlain, false},
		{"unit: update then update", unitUpdate, unitUpdate, true},
		{"unit: update then plain", unitUpdate, unitPlain, false},
		{"session: update then update", sessionUpdate, sessionUpdate, true},
		{"session: update then plain", sessionUpdate, sessionPlain, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := held(t, l, c.first, c.second); got != c.waits {
				t.Fatalf("the second command waited = %v, want %v", got, c.waits)
			}
		})
	}
}
