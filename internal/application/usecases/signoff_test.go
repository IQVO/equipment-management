package usecases_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// signedOnFixture has a reach truck RT-01 with a session, started at t0, and no event pending.
func signedOnFixture(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	id := f.signOn("RT-01").Session.ID
	f.events()
	return f, id
}

// Signing off ends the session, makes the unit available again, keeps the unit's pass and raises the end and then
// the unit's change.
func TestSignOffEndsTheSessionAndReleasesTheUnit(t *testing.T) {
	for reason, want := range map[string]string{"": "OPERATOR", "OPERATOR": "OPERATOR", "SUPERVISOR": "SUPERVISOR"} {
		t.Run("reason "+reason, func(t *testing.T) {
			f, id := signedOnFixture(t)
			f.clock.Advance(90 * time.Minute)
			got, err := f.svc.SignOff(context.Background(), id, reason)
			f.must(err)
			if got.Status != "ENDED" || got.EndedReason != want || got.EndedAt == nil || !got.EndedAt.Equal(t0.Add(90*time.Minute)) || got.Version != 2 {
				t.Fatalf("SignOff = %+v", got)
			}
			sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged"})
			if u, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); u.Status != "AVAILABLE" || u.Version != 3 {
				t.Fatalf("the unit = %+v, want AVAILABLE at version 3", u)
			}
			ev := f.store.Appended()[len(f.store.Appended())-2].(session.SignedOff)
			if string(ev.Reason) != want || ev.UnitStatus != "AVAILABLE" || ev.Version != 2 {
				t.Fatalf("the event = %+v", ev)
			}
			assertLockOrder(t, f.store)
		})
	}
}

// The unit keeps its pass through a sign-off: signing off does not void it.
func TestSignOffKeepsThePass(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	if _, err := f.submit("RT-01", 1, allOK()); err != nil {
		t.Fatal(err)
	}
	id := f.signOn("RT-01").Session.ID
	_, err := f.svc.SignOff(context.Background(), id, "")
	f.must(err)
	if u, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); u.LastPassAt == nil {
		t.Fatalf("the sign-off voided the pass: %+v", u)
	}
}

// Ending a session twice, by the operator or by the system, answers the stored session with its first reason and
// raises nothing, so a forced end racing the operator is no error.
func TestSignOffOfAnEndedSessionAnswersTheStoredOne(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	first, err := f.svc.EndSession(ctx, id, "SESSION_EXPIRED")
	f.must(err)
	f.events()
	f.clock.Advance(time.Hour)
	again, err := f.svc.SignOff(ctx, id, "SUPERVISOR")
	f.must(err)
	if again.EndedReason != "SESSION_EXPIRED" || !again.EndedAt.Equal(*first.EndedAt) || again.Version != 2 {
		t.Fatalf("the second end = %+v, want the first: %+v", again, first)
	}
	sameStrings(t, "events", f.events(), nil)
	if u, _ := f.svc.GetUnit(ctx, site, "RT-01"); u.Version != 3 {
		t.Fatalf("the unit moved again: %+v", u)
	}
}

// A replay of a sign-on after the sign-off must not sign the associate on by itself reading the ended session: the
// ended session is returned by its id, and a sign-on is a new session.
func TestAnEndedSessionIsStillReadableAndSignsNobodyOn(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	_, err := f.svc.SignOff(ctx, id, "")
	f.must(err)
	got, err := f.svc.GetSession(ctx, id)
	if err != nil || got.Status != "ENDED" {
		t.Fatalf("GetSession = %+v, %v", got, err)
	}
	if _, err := f.svc.GetActiveSessionForUnit(ctx, site, "RT-01"); err == nil {
		t.Fatal("an ended session is the unit's active session")
	}
}

// The reasons a person may name are OPERATOR and SUPERVISOR; the forced ends take the system's.
func TestEndReasonsAreClosedPerCommand(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	for _, reason := range []string{"SESSION_EXPIRED", "LICENCE_REVOKED", "LICENCE_EXPIRED", "UNIT_OUT_OF_SERVICE", "operator", "BOGUS"} {
		_, err := f.svc.SignOff(ctx, id, reason)
		isErr(t, "sign-off "+reason, err, usecases.ErrInvalidReasonCode)
		wantSlug(t, "sign-off "+reason, err, "invalid-reason-code")
	}
	for _, reason := range []string{"", "OPERATOR", "SUPERVISOR", "UNIT_OUT_OF_SERVICE", "BOGUS"} {
		_, err := f.svc.EndSession(ctx, id, reason)
		isErr(t, "end "+reason, err, usecases.ErrInvalidReasonCode)
		wantSlug(t, "end "+reason, err, "invalid-reason-code")
	}
	if p, _ := usecases.Describe(usecases.ErrInvalidReasonCode); !p.Final {
		t.Fatal("a bad reason code must be a final refusal")
	}
	sameStrings(t, "events after refusals", f.events(), nil)
	if got, _ := f.svc.GetSession(ctx, id); got.Status != "ACTIVE" {
		t.Fatalf("a refused end changed the session: %+v", got)
	}
}

// The forced ends carry the system's reasons into the event and release the unit as a sign-off does.
func TestForcedEnds(t *testing.T) {
	for _, reason := range []string{"SESSION_EXPIRED", "LICENCE_REVOKED", "LICENCE_EXPIRED"} {
		t.Run(reason, func(t *testing.T) {
			f, id := signedOnFixture(t)
			got, err := f.svc.EndSession(context.Background(), id, reason)
			f.must(err)
			if got.Status != "ENDED" || got.EndedReason != reason {
				t.Fatalf("EndSession = %+v", got)
			}
			sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged"})
			if u, _ := f.svc.GetUnit(context.Background(), site, "RT-01"); u.Status != "AVAILABLE" {
				t.Fatalf("the unit = %+v", u)
			}
		})
	}
}

func TestSignOffRefusals(t *testing.T) {
	f, _ := signedOnFixture(t)
	ctx := context.Background()
	for _, c := range []struct {
		name, id string
		is       error
		slug     string
	}{
		{"an id that is not a uuid", "nope", shared.ErrInvalidSessionID, "not-found"},
		{"a session that does not exist", memory.SeqSessionID(99).String(), ports.ErrNotFound, "not-found"},
	} {
		for _, call := range []func(string) error{
			func(id string) error { _, err := f.svc.SignOff(ctx, id, ""); return err },
			func(id string) error { _, err := f.svc.EndSession(ctx, id, "SESSION_EXPIRED"); return err },
			func(id string) error { _, err := f.svc.GetSession(ctx, id); return err },
		} {
			err := call(c.id)
			isErr(t, c.name, err, c.is)
			wantSlug(t, c.name, err, c.slug)
		}
	}
	sameStrings(t, "events", f.events(), nil)
}
