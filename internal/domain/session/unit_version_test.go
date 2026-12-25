package session_test

import (
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// A session event is keyed by the unit, so it carries the version the unit has after the command, the same one the unit's
// own event carries: a consumer keeping the highest version per unit then orders the events of both. The session's own
// version (1 while active, 2 once ended) stays on the event too.

func TestSignOnCarriesTheVersionTheUnitHasAfterIt(t *testing.T) {
	f := factsFor(t, equipment.StatusAvailable)
	s, _, err := session.SignOn(t0.Add(hour), sessID, f)
	if err != nil {
		t.Fatalf("SignOn: %v", err)
	}
	on := onlyEvent[session.SignedOn](t, s.PullEvents())
	av := onlyUnitEvent[equipment.AvailabilityChanged](t, f.Unit.PullEvents())
	if on.UnitVersion != f.Unit.Version() || on.UnitVersion != av.Version || on.UnitVersion != 4 || on.Version != 1 {
		t.Fatalf("SignedOn unit version %d (session version %d), unit %d, its event %d: want 4 for all three", on.UnitVersion, on.Version, f.Unit.Version(), av.Version)
	}
}

func TestEveryEndOfASessionCarriesTheVersionTheUnitHasAfterIt(t *testing.T) {
	now := t0.Add(2 * hour)
	for name, run := range map[string]func(*equipment.Unit, *session.Session) error{
		"sign-off": func(u *equipment.Unit, s *session.Session) error {
			_, err := s.SignOff(now, session.ReasonOperator, u)
			return err
		},
		"forced end": func(u *equipment.Unit, s *session.Session) error {
			_, err := s.SignOff(now, session.ReasonSessionExpired, u)
			return err
		},
		"take out of service": func(u *equipment.Unit, s *session.Session) error {
			_, err := session.TakeOutOfService(now, u, s, equipment.ReasonDamage)
			return err
		},
		"defect report": func(u *equipment.Unit, s *session.Session) error {
			_, err := session.ReportDefect(now, u, s)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, u := signedOn(t)
			before := u.Version()
			if err := run(u, s); err != nil {
				t.Fatal(err)
			}
			off := onlyEvent[session.SignedOff](t, s.PullEvents())
			av := onlyUnitEvent[equipment.AvailabilityChanged](t, u.PullEvents())
			if off.UnitVersion != u.Version() || off.UnitVersion != av.Version || off.UnitVersion != before+1 || off.Version != 2 {
				t.Fatalf("SignedOff unit version %d (session version %d), unit %d, its event %d: want %d for the three", off.UnitVersion, off.Version, u.Version(), av.Version, before+1)
			}
		})
	}
}

// End touches no unit, so the event it raises names none: the use cases never call it, and an encoder refuses an event
// with no unit version rather than publish a version that orders nothing.
func TestEndOfASessionWithNoUnitCarriesNoUnitVersion(t *testing.T) {
	s, _ := signedOn(t)
	if _, err := s.End(t0.Add(hour), session.ReasonSessionExpired); err != nil {
		t.Fatal(err)
	}
	if off := onlyEvent[session.SignedOff](t, s.PullEvents()); off.UnitVersion != 0 || off.Version != 2 {
		t.Fatalf("SignedOff = %+v", off)
	}
}
