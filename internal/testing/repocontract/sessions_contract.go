package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// RunSessionRepoContract runs the contract of ports.SessionRepo that needs one writer: misses, the round trip, the
// version guard, the active lookups and the two active-session rules.
func RunSessionRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"sessions-miss-is-not-found": sessionMiss, "sessions-round-trip": sessionRoundTrip, "sessions-version-guard": sessionVersionGuard,
		"sessions-active-lookups": sessionActiveLookups, "sessions-one-active-per-unit": sessionOnePerUnit,
		"sessions-one-active-per-associate": sessionOnePerAssociate, "sessions-the-unit-rule-comes-first": sessionUnitRuleFirst,
		"sessions-an-ended-session-blocks-nobody": sessionEndedBlocksNobody, "sessions-a-refused-insert-keeps-nothing": sessionRefusedKeepsNothing,
		"sessions-pending-events-are-not-saved": sessionEventsNotSaved, "sessions-locking-reads-are-reads": sessionLockingReads,
		"sessions-roll-back-with-their-unit-of-work": sessionRollback,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func notFound(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("%s = %v, want ErrNotFound", what, err)
	}
}

func sessionMiss(t *testing.T, e Env) {
	ctx := context.Background()
	_, err := e.Sessions.Get(ctx, sessionID(1))
	notFound(t, "Get", err)
	_, err = e.Sessions.GetForUpdate(ctx, sessionID(1))
	notFound(t, "GetForUpdate", err)
	_, err = e.Sessions.ActiveByUnit(ctx, unitID(1))
	notFound(t, "ActiveByUnit", err)
	_, err = e.Sessions.ActiveByUnitForUpdate(ctx, unitID(1))
	notFound(t, "ActiveByUnitForUpdate", err)
	_, err = e.Sessions.ActiveByAssociate(ctx, "A-1")
	notFound(t, "ActiveByAssociate", err)
}

// A session comes back as it was saved, with or without a station and limits, active or ended, and an instant is the
// same instant whatever zone it was written in.
func sessionRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	zone := time.FixedZone("UTC-3", -3*60*60)
	plain := signedOn(t, 1, 1, "A-1", created.In(zone))
	richType := truck(t, "reach-truck")
	richUnit, err := equipment.RegisterUnit(created, unitID(2), site, "RT-1", richType, false)
	must(t, err)
	pol, _ := policy.Default(site)
	rich, _, err := session.SignOn(created.Add(time.Minute), sessionID(2), session.SignOnFacts{Unit: richUnit, Type: richType, Policy: pol, Associate: "A-2", Station: "PACK-04"})
	must(t, err)
	rich.PullEvents()
	over := ended(t, signedOn(t, 3, 3, "A-3", created), created.Add(time.Hour).In(zone), session.ReasonSupervisor)
	for _, s := range []*session.Session{plain, rich, over} {
		expected := int64(0)
		must(t, e.Sessions.Save(ctx, s, expected))
		got, err := e.Sessions.Get(ctx, s.ID())
		if err != nil || !sameSnapshot(got.Snapshot(), s.Snapshot()) {
			t.Fatalf("Get = %+v, %v; want %+v", got.Snapshot(), err, s.Snapshot())
		}
	}
	if got, _ := e.Sessions.Get(ctx, sessionID(2)); got.Limits().Positions != 2 || got.Limits().MaxLoadKg != 1600 {
		t.Fatalf("the limits were not kept: %+v", got.Limits())
	}
	if got, _ := e.Sessions.Get(ctx, sessionID(2)); !reflect.DeepEqual(got.Capabilities(), rich.Capabilities()) {
		t.Fatalf("the grants changed: %v, want %v", got.Capabilities(), rich.Capabilities())
	}
}

// sameSnapshot compares two snapshots, instants as instants.
func sameSnapshot(a, b session.Snapshot) bool {
	if !a.StartedAt.Equal(b.StartedAt) || (a.EndedAt == nil) != (b.EndedAt == nil) || (a.EndedAt != nil && !a.EndedAt.Equal(*b.EndedAt)) {
		return false
	}
	a.StartedAt, b.StartedAt, a.EndedAt, b.EndedAt = time.Time{}, time.Time{}, nil, nil
	return reflect.DeepEqual(a, b)
}

func sessionVersionGuard(t *testing.T, e Env) {
	ctx := context.Background()
	s := signedOn(t, 1, 1, "A-1", created)
	must(t, e.Sessions.Save(ctx, s, 0))
	if err := e.Sessions.Save(ctx, s, 0); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an insert of an id that exists = %v, want ErrConcurrentUpdate", err)
	}
	ended(t, s, created.Add(time.Hour), session.ReasonOperator)
	if err := e.Sessions.Save(ctx, s, 9); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("a stale version = %v, want ErrConcurrentUpdate", err)
	}
	other := signedOn(t, 2, 2, "A-2", created)
	if err := e.Sessions.Save(ctx, other, 1); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an update of a session that does not exist = %v, want ErrConcurrentUpdate", err)
	}
	must(t, e.Sessions.Save(ctx, s, 1))
	if got, _ := e.Sessions.Get(ctx, s.ID()); got.Version() != 2 || got.Active() {
		t.Fatalf("the update is not stored: %+v", got.Snapshot())
	}
	if err := e.Sessions.Save(ctx, s, 1); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("the same expectation twice = %v, want ErrConcurrentUpdate", err)
	}
}

// The active lookups find the ACTIVE session only, by unit and by associate, and stop finding it once it ended.
func sessionActiveLookups(t *testing.T, e Env) {
	ctx := context.Background()
	s := signedOn(t, 1, 1, "A-1", created)
	must(t, e.Sessions.Save(ctx, s, 0))
	if got, err := e.Sessions.ActiveByUnit(ctx, unitID(1)); err != nil || got.ID() != s.ID() {
		t.Fatalf("ActiveByUnit = %v, %v", got, err)
	}
	if got, err := e.Sessions.ActiveByAssociate(ctx, "A-1"); err != nil || got.ID() != s.ID() {
		t.Fatalf("ActiveByAssociate = %v, %v", got, err)
	}
	_, err := e.Sessions.ActiveByUnit(ctx, unitID(2))
	notFound(t, "ActiveByUnit of another unit", err)
	_, err = e.Sessions.ActiveByAssociate(ctx, "A-2")
	notFound(t, "ActiveByAssociate of another associate", err)
	ended(t, s, created.Add(time.Hour), session.ReasonOperator)
	must(t, e.Sessions.Save(ctx, s, 1))
	_, err = e.Sessions.ActiveByUnit(ctx, unitID(1))
	notFound(t, "ActiveByUnit of an ended session", err)
	_, err = e.Sessions.ActiveByAssociate(ctx, "A-1")
	notFound(t, "ActiveByAssociate of an ended session", err)
	if _, err := e.Sessions.Get(ctx, s.ID()); err != nil {
		t.Fatalf("an ended session is still a session: %v", err)
	}
}

// Two associates cannot be on one unit: the second ACTIVE insert is refused, whatever the lookup before it said.
func sessionOnePerUnit(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	if err := e.Sessions.Save(ctx, signedOn(t, 2, 1, "A-2", created), 0); !errors.Is(err, repository.ErrUnitHasActiveSession) {
		t.Fatalf("a second active session on one unit = %v, want ErrUnitHasActiveSession", err)
	}
}

// One associate cannot be on two units.
func sessionOnePerAssociate(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	if err := e.Sessions.Save(ctx, signedOn(t, 2, 2, "A-1", created), 0); !errors.Is(err, repository.ErrAssociateHasActiveSession) {
		t.Fatalf("a second active session of one associate = %v, want ErrAssociateHasActiveSession", err)
	}
}

// When both rules are broken the unit's is the one reported: it is the earlier row of the refusal table.
func sessionUnitRuleFirst(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	must(t, e.Sessions.Save(ctx, signedOn(t, 2, 2, "A-2", created), 0))
	err := e.Sessions.Save(ctx, signedOn(t, 3, 1, "A-2", created), 0)
	if !errors.Is(err, repository.ErrUnitHasActiveSession) || errors.Is(err, repository.ErrAssociateHasActiveSession) {
		t.Fatalf("a session that breaks both rules = %v, want ErrUnitHasActiveSession alone", err)
	}
}

// An ended session holds neither the unit nor the associate: the same pair can sign on again.
func sessionEndedBlocksNobody(t *testing.T, e Env) {
	ctx := context.Background()
	first := signedOn(t, 1, 1, "A-1", created)
	must(t, e.Sessions.Save(ctx, first, 0))
	ended(t, first, created.Add(time.Hour), session.ReasonOperator)
	must(t, e.Sessions.Save(ctx, first, 1))
	must(t, e.Sessions.Save(ctx, signedOn(t, 2, 1, "A-1", created.Add(2*time.Hour)), 0))
	if got, err := e.Sessions.ActiveByUnit(ctx, unitID(1)); err != nil || got.ID() != sessionID(2) {
		t.Fatalf("ActiveByUnit = %v, %v; want the second session", got, err)
	}
	// An ended session inserted whole (history) breaks no rule either.
	must(t, e.Sessions.Save(ctx, ended(t, signedOn(t, 3, 1, "A-1", created), created.Add(time.Minute), session.ReasonOperator), 0))
}

// A refused insert leaves no row behind.
func sessionRefusedKeepsNothing(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	if err := e.Sessions.Save(ctx, signedOn(t, 2, 1, "A-2", created), 0); err == nil {
		t.Fatal("the second session on one unit was accepted")
	}
	_, err := e.Sessions.Get(ctx, sessionID(2))
	notFound(t, "Get of the refused session", err)
	_, err = e.Sessions.ActiveByAssociate(ctx, "A-2")
	notFound(t, "ActiveByAssociate of the refused session's associate", err)
}

// What a session raised is not stored: a session read back has no pending event.
func sessionEventsNotSaved(t *testing.T, e Env) {
	ctx := context.Background()
	ty := aid(t, "cart")
	u, err := equipment.RegisterUnit(created, unitID(1), site, "U-1", ty, false)
	must(t, err)
	pol, _ := policy.Default(site)
	s, _, err := session.SignOn(created, sessionID(1), session.SignOnFacts{Unit: u, Type: ty, Policy: pol, Associate: "A-1"})
	must(t, err)
	must(t, e.Sessions.Save(ctx, s, 0))
	got, err := e.Sessions.Get(ctx, sessionID(1))
	must(t, err)
	if evs := got.PullEvents(); len(evs) != 0 {
		t.Fatalf("a session read back holds events: %v", evs)
	}
}

// The locking reads answer what the plain ones do.
func sessionLockingReads(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Sessions.Save(ctx, signedOn(t, 1, 1, "A-1", created), 0))
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error {
		byID, err := e.Sessions.GetForUpdate(ctx, sessionID(1))
		if err != nil || byID.ID() != sessionID(1) {
			t.Errorf("GetForUpdate = %v, %v", byID, err)
		}
		byUnit, err := e.Sessions.ActiveByUnitForUpdate(ctx, unitID(1))
		if err != nil || byUnit.ID() != sessionID(1) {
			t.Errorf("ActiveByUnitForUpdate = %v, %v", byUnit, err)
		}
		return nil
	}))
}

// A session saved in a unit of work that fails is not kept, and the unit and the associate it would have held stay
// free; an earlier commit survives.
func sessionRollback(t *testing.T, e Env) {
	ctx := context.Background()
	kept := signedOn(t, 1, 1, "A-1", created)
	must(t, e.Sessions.Save(ctx, kept, 0))
	boom := errors.New("boom")
	err := e.UoW.Do(ctx, func(ctx context.Context) error {
		must(t, e.Sessions.Save(ctx, signedOn(t, 2, 2, "A-2", created), 0))
		ended(t, kept, created.Add(time.Hour), session.ReasonOperator)
		must(t, e.Sessions.Save(ctx, kept, 1))
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Do = %v", err)
	}
	_, err = e.Sessions.Get(ctx, sessionID(2))
	notFound(t, "Get of a rolled-back session", err)
	if got, err := e.Sessions.Get(ctx, sessionID(1)); err != nil || !got.Active() || got.Version() != 1 {
		t.Fatalf("the earlier session = %+v, %v; want it active at version 1", got, err)
	}
	must(t, e.Sessions.Save(ctx, signedOn(t, 3, 2, "A-2", created), 0))
}
