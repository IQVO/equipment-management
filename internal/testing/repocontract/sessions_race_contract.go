package repocontract

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// RunSessionRaceContract runs the cases of ports.SessionRepo that need writers racing. A lookup before the insert
// passes every single-threaded case and fails these: the two active-session rules must hold in the store itself.
func RunSessionRaceContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"concurrent-sign-ons-on-one-unit": raceOneUnit, "concurrent-sign-ons-of-one-associate": raceOneAssociate,
		"concurrent-stale-session-updates": raceStaleEnds, "concurrent-locked-session-ends": raceLockedEnds,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

// Associates racing to sign on to one unit: exactly one wins, the rest get ErrUnitHasActiveSession, and one session
// is active.
func raceOneUnit(t *testing.T, e Env) {
	ctx := context.Background()
	sessions := make([]*session.Session, writers)
	for i := range sessions {
		sessions[i] = signedOn(t, i+1, 1, fmt.Sprintf("A-%d", i+1), created)
	}
	errs := race(writers, func(i int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error { return e.Sessions.Save(ctx, sessions[i], 0) })
	})
	if won := countWinners(t, errs, repository.ErrUnitHasActiveSession); won != 1 {
		t.Fatalf("%d sign-ons won, want exactly 1", won)
	}
	if got, err := e.Sessions.List(ctx, repository.SessionFilter{Site: site, Limit: 100}); err != nil || len(got) != 1 {
		t.Fatalf("%d sessions remain (%v), want 1", len(got), err)
	}
}

// One associate racing to sign on to several units: exactly one wins, the rest get ErrAssociateHasActiveSession.
func raceOneAssociate(t *testing.T, e Env) {
	ctx := context.Background()
	sessions := make([]*session.Session, writers)
	for i := range sessions {
		sessions[i] = signedOn(t, i+1, i+1, "A-1", created)
	}
	errs := race(writers, func(i int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error { return e.Sessions.Save(ctx, sessions[i], 0) })
	})
	if won := countWinners(t, errs, repository.ErrAssociateHasActiveSession); won != 1 {
		t.Fatalf("%d sign-ons won, want exactly 1", won)
	}
}

// Enders that all loaded version 1 and then save: one wins, the others get ErrConcurrentUpdate.
func raceStaleEnds(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	loaded := make([]*session.Session, writers)
	for i := range loaded {
		s, err := e.Sessions.Get(ctx, sessionID(1))
		must(t, err)
		ended(t, s, created.Add(time.Duration(i+1)*time.Minute), session.ReasonOperator)
		loaded[i] = s
	}
	errs := race(writers, func(i int) error { return e.Sessions.Save(ctx, loaded[i], 1) })
	if won := countWinners(t, errs, repository.ErrConcurrentUpdate); won != 1 {
		t.Fatalf("%d enders won, want exactly 1", won)
	}
}

// Enders that read the unit's active session under lock inside a unit of work are serialised: exactly one finds it
// and ends it, the rest find it gone, and none is refused by the version guard.
func raceLockedEnds(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	errs := race(writers, func(i int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error {
			s, err := e.Sessions.ActiveByUnitForUpdate(ctx, unitID(1))
			if err != nil {
				return err
			}
			loaded := int64(s.Version())
			if _, err := s.End(created.Add(time.Duration(i+1)*time.Minute), session.ReasonOperator); err != nil {
				return err
			}
			return e.Sessions.Save(ctx, s, loaded)
		})
	})
	if won := countWinners(t, errs, ports.ErrNotFound); won != 1 {
		t.Fatalf("%d enders won, want exactly 1", won)
	}
	for _, err := range errs {
		if errors.Is(err, repository.ErrConcurrentUpdate) {
			t.Fatalf("a locked ender was refused by the version guard: %v", err)
		}
	}
}
