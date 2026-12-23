package session_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// signedOn returns a session started at t0 by a real sign-on, with the unit it put in use; no pending events.
func signedOn(t fataler) (*session.Session, *equipment.Unit) {
	t.Helper()
	ty := truck(t)
	u := unitIn(t, ty, unitID, equipment.StatusAvailable, t0.Add(-hour))
	s, _, err := session.SignOn(t0, sessID, session.SignOnFacts{Unit: u, Type: ty, Policy: policyWith(t, settingsOf(false, false)), Associate: ana, Station: "PACK-04"})
	if err != nil {
		t.Fatalf("SignOn: %v", err)
	}
	s.PullEvents()
	u.PullEvents()
	return s, u
}

func TestSignOffReleasesTheUnitAndKeepsItsPass(t *testing.T) {
	for _, reason := range []session.Reason{session.ReasonOperator, session.ReasonSupervisor, session.ReasonSessionExpired, session.ReasonLicenceRevoked, session.ReasonLicenceExpired} {
		t.Run(string(reason), func(t *testing.T) {
			s, u := signedOn(t)
			end := t0.Add(3 * hour)
			ended, err := s.SignOff(end, reason, u)
			if err != nil || !ended {
				t.Fatalf("SignOff = %v, %v", ended, err)
			}
			checkSignedOff(t, s, end, reason)
			av := onlyUnitEvent[equipment.AvailabilityChanged](t, u.PullEvents())
			if av.Status != equipment.StatusAvailable || av.PreviousStatus != equipment.StatusInUse || u.Status() != equipment.StatusAvailable {
				t.Fatalf("unit event = %+v, unit %s", av, u.Status())
			}
			if _, has := u.LastPassAt(); !has {
				t.Fatal("signing off voided the pass")
			}
		})
	}
}

func checkSignedOff(t *testing.T, s *session.Session, end time.Time, reason session.Reason) {
	t.Helper()
	off := onlyEvent[session.SignedOff](t, s.PullEvents())
	if off.SessionID != sessID || off.UnitID != unitID || off.Site != site || off.UnitCode != "RT-01" || off.TypeCode != truckTyp || off.AssociateID != ana || off.StationID != "PACK-04" {
		t.Fatalf("SignedOff = %+v", off)
	}
	if !off.EndedAt.Equal(end) || off.Reason != reason || off.UnitStatus != equipment.StatusAvailable || off.Version != 2 {
		t.Fatalf("SignedOff = %+v", off)
	}
	checkEnded(t, s, end, reason)
}

func checkEnded(t *testing.T, s *session.Session, end time.Time, reason session.Reason) {
	t.Helper()
	at, isEnded := s.EndedAt()
	got, hasReason := s.EndedReason()
	if s.Active() || s.Status() != session.StatusEnded || !isEnded || !at.Equal(end) || !hasReason || got != reason || s.Version() != 2 {
		t.Fatalf("session = %+v", s.Snapshot())
	}
}

// A forced end that raced the operator is no error: the session says what ended it first and nothing is raised.
func TestSignOffTwiceIsNoOp(t *testing.T) {
	s, u := signedOn(t)
	if _, err := s.SignOff(t0.Add(hour), session.ReasonLicenceRevoked, u); err != nil {
		t.Fatal(err)
	}
	s.PullEvents()
	u.PullEvents()
	version := u.Version()
	ended, err := s.SignOff(t0.Add(2*hour), session.ReasonOperator, u)
	if err != nil || ended || s.PullEvents() != nil || u.PullEvents() != nil || u.Version() != version {
		t.Fatalf("second SignOff = %v, %v", ended, err)
	}
	if r, _ := s.EndedReason(); r != session.ReasonLicenceRevoked {
		t.Fatalf("reason = %s, want the original", r)
	}
	if at, _ := s.EndedAt(); !at.Equal(t0.Add(hour)) {
		t.Fatalf("ended at = %v, want the original", at)
	}
	// An end for any reason is the same no-op.
	for _, r := range []session.Reason{session.ReasonOperator, session.ReasonUnitOutOfService} {
		if ended, err := s.End(t0.Add(5*hour), r); ended || err != nil {
			t.Fatalf("End(%s) of an ended session = %v, %v", r, ended, err)
		}
	}
	// A reason that does not exist is refused even then.
	if _, err := s.End(t0, "BOGUS"); !errors.Is(err, session.ErrInvalidReason) {
		t.Fatalf("End(BOGUS) = %v", err)
	}
}

func TestSignOffRefusals(t *testing.T) {
	cases := []struct {
		name   string
		reason session.Reason
		unit   func(*equipment.Unit) *equipment.Unit
		now    time.Time
		want   error
	}{
		{"out of service reason", session.ReasonUnitOutOfService, func(u *equipment.Unit) *equipment.Unit { return u }, t0, session.ErrInvalidReason},
		{"unknown reason", "BOGUS", func(u *equipment.Unit) *equipment.Unit { return u }, t0, session.ErrInvalidReason},
		{"no unit", session.ReasonOperator, func(*equipment.Unit) *equipment.Unit { return nil }, t0, session.ErrUnitMismatch},
		{"another unit", session.ReasonOperator, func(*equipment.Unit) *equipment.Unit {
			return unitIn(t, truck(t), otherID, equipment.StatusInUse, time.Time{})
		}, t0, session.ErrUnitMismatch},
		{"before the start", session.ReasonOperator, func(u *equipment.Unit) *equipment.Unit { return u }, t0.Add(-time.Second), session.ErrEndedBeforeStarted},
		{"unit not in use", session.ReasonOperator, func(*equipment.Unit) *equipment.Unit {
			return unitIn(t, truck(t), unitID, equipment.StatusAvailable, time.Time{})
		}, t0, equipment.ErrIllegalTransition},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, u := signedOn(t)
			v := u.Version()
			ended, err := s.SignOff(c.now, c.reason, c.unit(u))
			isErr(t, c.name, err, c.want)
			if ended || !s.Active() || s.Version() != 1 || s.PullEvents() != nil || u.Version() != v || u.PullEvents() != nil {
				t.Fatal("a refusal changed something")
			}
		})
	}
}

func TestEndDoesNotTouchAUnit(t *testing.T) {
	s, u := signedOn(t)
	if ended, err := s.End(t0.Add(hour), session.ReasonLicenceExpired); !ended || err != nil {
		t.Fatalf("End = %v, %v", ended, err)
	}
	off := onlyEvent[session.SignedOff](t, s.PullEvents())
	if off.Reason != session.ReasonLicenceExpired || off.UnitStatus != equipment.StatusAvailable || u.Status() != equipment.StatusInUse {
		t.Fatalf("SignedOff = %+v, unit %s", off, u.Status())
	}
	if _, err := mustActive(t).End(t0.Add(-time.Second), session.ReasonOperator); !errors.Is(err, session.ErrEndedBeforeStarted) {
		t.Fatalf("End before the start = %v", err)
	}
	if _, err := mustActive(t).End(t0, "BOGUS"); !errors.Is(err, session.ErrInvalidReason) {
		t.Fatalf("End(BOGUS) = %v", err)
	}
}

func mustActive(t fataler) *session.Session {
	s, _ := signedOn(t)
	return s
}

func TestTheUnitLeavesServiceAfterItsSessionEnds(t *testing.T) {
	now := t0.Add(2 * hour)
	for name, run := range map[string]func(*equipment.Unit, *session.Session) (bool, error){
		"take out of service": func(u *equipment.Unit, s *session.Session) (bool, error) {
			return session.TakeOutOfService(now, u, s, equipment.ReasonDamage)
		},
		"defect report": func(u *equipment.Unit, s *session.Session) (bool, error) { return session.ReportDefect(now, u, s) },
	} {
		t.Run(name, func(t *testing.T) {
			s, u := signedOn(t)
			ended, err := run(u, s)
			if err != nil || !ended {
				t.Fatalf("= %v, %v", ended, err)
			}
			off := onlyEvent[session.SignedOff](t, s.PullEvents())
			av := onlyUnitEvent[equipment.AvailabilityChanged](t, u.PullEvents())
			if off.Reason != session.ReasonUnitOutOfService || off.UnitStatus != equipment.StatusOutOfService || !off.EndedAt.Equal(now) || off.Version != 2 {
				t.Fatalf("SignedOff = %+v", off)
			}
			if av.Status != equipment.StatusOutOfService || av.PreviousStatus != equipment.StatusInUse || av.Reason == "" || u.Status() != equipment.StatusOutOfService || s.Active() {
				t.Fatalf("unit event = %+v, unit %s, session %s", av, u.Status(), s.Status())
			}
		})
	}
}

func TestOutOfServiceWithNoSession(t *testing.T) {
	ty := truck(t)
	u := unitIn(t, ty, unitID, equipment.StatusAvailable, t0)
	ended, err := session.TakeOutOfService(t0, u, nil, equipment.ReasonRepair)
	if err != nil || ended || u.Status() != equipment.StatusOutOfService {
		t.Fatalf("= %v, %v, unit %s", ended, err, u.Status())
	}
	// An ended session of the unit is no session in the way.
	u2 := unitIn(t, ty, unitID, equipment.StatusCharging, time.Time{})
	if ended, err := session.TakeOutOfService(t0, u2, endedSession(t, ty), equipment.ReasonRepair); err != nil || ended {
		t.Fatalf("with an ended session: %v, %v", ended, err)
	}
}

func TestOutOfServiceRefusals(t *testing.T) {
	ty := truck(t)
	cases := []struct {
		name string
		run  func(u *equipment.Unit, s *session.Session) (bool, error)
		unit func() *equipment.Unit
		sess func() *session.Session
		want error
	}{
		{"no unit", func(_ *equipment.Unit, s *session.Session) (bool, error) {
			return session.ReportDefect(t0, nil, s)
		}, func() *equipment.Unit { return nil }, func() *session.Session { return nil }, session.ErrUnitNotFound},
		{"in use, no session", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusInUse, time.Time{}) }, func() *session.Session { return nil }, session.ErrInconsistentFacts},
		{"not in use, active session", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusAvailable, time.Time{}) },
			func() *session.Session { return activeSession(t, sessID, unitID, ana, ty) }, session.ErrInconsistentFacts},
		{"session of another unit", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusInUse, time.Time{}) },
			func() *session.Session { return activeSession(t, sessID, otherID, ana, ty) }, session.ErrUnitMismatch},
		{"before the session started", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusInUse, time.Time{}) },
			func() *session.Session { return activeSession(t, sessID, unitID, ana, ty) }, session.ErrEndedBeforeStarted},
		{"unit already out of service", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusOutOfService, time.Time{}) },
			func() *session.Session { return nil }, equipment.ErrAlreadyOutOfService},
		{"a reason a person may not name", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusInUse, time.Time{}) },
			func() *session.Session { return activeSession(t, sessID, unitID, ana, ty) }, equipment.ErrInvalidReason},
		{"defect on a unit not in use", nil, func() *equipment.Unit { return unitIn(t, ty, unitID, equipment.StatusAvailable, time.Time{}) },
			func() *session.Session { return nil }, equipment.ErrIllegalTransition},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u, s := c.unit(), c.sess()
			now := t0.Add(hour)
			var ended bool
			var err error
			switch {
			case c.run != nil:
				ended, err = c.run(u, s)
			case c.name == "before the session started":
				ended, err = session.ReportDefect(t0.Add(-time.Second), u, s)
			case c.name == "a reason a person may not name":
				ended, err = session.TakeOutOfService(now, u, s, equipment.ReasonDefectReported)
			case c.name == "defect on a unit not in use":
				ended, err = session.ReportDefect(now, u, s)
			default:
				ended, err = session.TakeOutOfService(now, u, s, equipment.ReasonRepair)
			}
			isErr(t, c.name, err, c.want)
			if ended {
				t.Fatal("a refusal ended a session")
			}
			if u != nil && (u.Version() != 3 || u.PullEvents() != nil) {
				t.Fatal("a refusal changed the unit")
			}
			if s != nil && (!s.Active() || s.PullEvents() != nil) {
				t.Fatal("a refusal ended the session")
			}
		})
	}
}

func TestDueAndExpiry(t *testing.T) {
	s, _ := signedOn(t)
	max := 12 * hour
	if !s.ExpiresAt(max).Equal(t0.Add(max)) {
		t.Fatalf("ExpiresAt = %v", s.ExpiresAt(max))
	}
	for _, c := range []struct {
		at  time.Time
		due bool
	}{{t0, false}, {t0.Add(max - time.Nanosecond), false}, {t0.Add(max), true}, {t0.Add(max + time.Hour), true}} {
		if got := s.Due(c.at, max); got != c.due {
			t.Errorf("Due(%v) = %v, want %v", c.at, got, c.due)
		}
	}
	if _, err := s.End(t0.Add(max), session.ReasonSessionExpired); err != nil {
		t.Fatal(err)
	}
	if s.Due(t0.Add(2*max), max) {
		t.Fatal("an ended session is due")
	}
}

func TestReasons(t *testing.T) {
	all := []session.Reason{session.ReasonOperator, session.ReasonSupervisor, session.ReasonSessionExpired, session.ReasonLicenceRevoked, session.ReasonLicenceExpired, session.ReasonUnitOutOfService}
	for _, r := range all {
		wantPerson := r == session.ReasonOperator || r == session.ReasonSupervisor
		wantStatus := equipment.StatusAvailable
		if r == session.ReasonUnitOutOfService {
			wantStatus = equipment.StatusOutOfService
		}
		if !r.Valid() || r.ByPerson() != wantPerson || r.UnitStatusAfter() != wantStatus {
			t.Errorf("%s: valid %v person %v unit status %s", r, r.Valid(), r.ByPerson(), r.UnitStatusAfter())
		}
	}
	for _, r := range []session.Reason{"", "operator", "BOGUS", "OTHER"} {
		if r.Valid() || r.ByPerson() {
			t.Errorf("%q is accepted", r)
		}
	}
	if !session.StatusActive.Valid() || !session.StatusEnded.Valid() || session.Status("").Valid() || session.Status("active").Valid() {
		t.Fatal("Status.Valid is wrong")
	}
}

func TestReasonForLicence(t *testing.T) {
	for v, want := range map[licence.Verdict]session.Reason{
		licence.Missing: session.ReasonLicenceRevoked, licence.NotYetValid: session.ReasonLicenceRevoked, licence.Expired: session.ReasonLicenceExpired,
	} {
		if got, ends := session.ReasonForLicence(v); !ends || got != want {
			t.Errorf("ReasonForLicence(%s) = %s, %v; want %s", v, got, ends, want)
		}
	}
	if got, ends := session.ReasonForLicence(licence.Valid); ends || got != "" {
		t.Errorf("a valid licence ends a session: %s, %v", got, ends)
	}
}

func TestEventNamesAndMessages(t *testing.T) {
	if (session.SignedOn{}).EventName() != "SignedOn" || (session.SignedOff{}).EventName() != "SignedOff" {
		t.Fatal("event names changed")
	}
	with := (&session.InspectionRequired{HasPass: true, ValidUntil: t0}).Error()
	without := (&session.InspectionRequired{}).Error()
	if with == without || with[:len(without)] != without || with[len(without):] == "" {
		t.Fatalf("messages = %q / %q", with, without)
	}
}
