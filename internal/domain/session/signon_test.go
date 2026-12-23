package session_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// factsFor is the facts of a plain sign-on of Ana to a truck in a status, with the policy off: nothing else in
// the world. A test changes the field it is about.
func factsFor(t fataler, status equipment.Status) session.SignOnFacts {
	ty := truck(t)
	return session.SignOnFacts{
		Unit: unitIn(t, ty, unitID, status, t0.Add(-hour)), Type: ty, Policy: policyWith(t, settingsOf(false, false)), Associate: ana,
	}
}

func awaiting(t fataler) session.SignOnFacts {
	f := factsFor(t, equipment.StatusAwaitingInspection)
	return f
}

func TestLegacySignOnNeedsNoLicenceAndNoInspection(t *testing.T) {
	now := t0.Add(2 * hour)
	for _, status := range []equipment.Status{equipment.StatusAvailable, equipment.StatusAwaitingInspection} {
		f := factsFor(t, status)
		s, d, err := session.SignOn(now, sessID, f)
		if err != nil || d.AlreadySignedOn() || d.LicenceChecked || d.InspectionChecked {
			t.Fatalf("from %s: %v %+v", status, err, d)
		}
		if s.Status() != session.StatusActive || f.Unit.Status() != equipment.StatusInUse || s.Associate() != ana {
			t.Fatalf("from %s: session %s, unit %s", status, s.Status(), f.Unit.Status())
		}
		// Exactly the two facts: the session's sign-on and the unit's change to IN_USE.
		on := onlyEvent[session.SignedOn](t, s.PullEvents())
		av := onlyUnitEvent[equipment.AvailabilityChanged](t, f.Unit.PullEvents())
		if on.UnitStatus != equipment.StatusInUse || av.Status != equipment.StatusInUse || av.PreviousStatus != status {
			t.Fatalf("events: %+v %+v", on, av)
		}
	}
}

func TestSignOnRaisesTheFactsAConsumerNeeds(t *testing.T) {
	now := t0.Add(2 * hour)
	f := factsFor(t, equipment.StatusAvailable)
	f.Policy = policyWith(t, settingsOf(true, true))
	f.Licence = validLicence(t, ana)
	f.Station = "PACK-04"
	s, d, err := session.SignOn(now, sessID, f)
	if err != nil || !d.LicenceChecked || !d.InspectionChecked {
		t.Fatalf("SignOn = %v %+v", err, d)
	}
	on := onlyEvent[session.SignedOn](t, s.PullEvents())
	checkSignedOnEvent(t, on, now)
	caps := []shared.Capability{"access:lift-high", "equip:reach-truck", "hu:pallet"}
	if !slices.Equal(on.Capabilities, caps) || !slices.Equal(s.Capabilities(), caps) || on.Limits != (session.Limits{Positions: 1, MaxLoadKg: 1600}) || s.Limits() != on.Limits {
		t.Fatalf("SignedOn capabilities/limits = %v %+v; session %v", on.Capabilities, on.Limits, s.Capabilities())
	}
	checkSessionAccessors(t, s, now)
	// The grants are a copy: a caller cannot change the session or the event through each other.
	s.Capabilities()[0] = "access:x"
	on.Capabilities[0] = "access:x"
	if s.Capabilities()[0] != "access:lift-high" {
		t.Fatal("the session's capabilities were changed through an accessor")
	}
	if _, ok := mustAnonymous(t).Station(); ok {
		t.Fatal("a session without a station reports one")
	}
}

func checkSignedOnEvent(t *testing.T, on session.SignedOn, now time.Time) {
	t.Helper()
	if on.SessionID != sessID || on.UnitID != unitID || on.Site != site || on.UnitCode != "RT-01" || on.TypeCode != truckTyp || on.AssociateID != ana || on.StationID != "PACK-04" {
		t.Fatalf("SignedOn = %+v", on)
	}
	if !on.StartedAt.Equal(now) || !on.LicenceChecked || !on.InspectionChecked || on.UnitStatus != equipment.StatusInUse || on.Version != 1 {
		t.Fatalf("SignedOn = %+v", on)
	}
}

func TestSignedOnEventHoldsItsOwnCopyOfTheGrants(t *testing.T) {
	s := mustAnonymous(t)
	on := onlyEvent[session.SignedOn](t, s.PullEvents())
	on.Capabilities[0] = "access:x"
	if s.Capabilities()[0] != "access:lift-high" {
		t.Fatal("the event shares the session's grants")
	}
}

func checkSessionAccessors(t *testing.T, s *session.Session, now time.Time) {
	t.Helper()
	if st, ok := s.Station(); !ok || st != "PACK-04" || s.UnitID() != unitID || s.Site() != site || s.UnitCode() != "RT-01" || s.TypeCode() != truckTyp || s.ID() != sessID || s.Version() != 1 {
		t.Fatalf("session = %+v", s.Snapshot())
	}
	if !s.StartedAt().Equal(now) || !s.Active() {
		t.Fatalf("session = %+v", s.Snapshot())
	}
}

func mustAnonymous(t fataler) *session.Session {
	f := factsFor(t, equipment.StatusAvailable)
	s, _, err := session.SignOn(t0, sessID, f)
	if err != nil {
		t.Fatalf("SignOn: %v", err)
	}
	return s
}

func TestEachRefusal(t *testing.T) {
	stale := t0.Add(-9 * hour)
	cases := []struct {
		name  string
		facts func() session.SignOnFacts
		want  error
	}{
		{"unit unknown", func() session.SignOnFacts { f := factsFor(t, equipment.StatusAvailable); f.Unit = nil; return f }, session.ErrUnitNotFound},
		{"unit out of service", func() session.SignOnFacts { return factsFor(t, equipment.StatusOutOfService) }, session.ErrUnitOutOfService},
		{"unit in use by another", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusInUse)
			f.OnUnit = activeSession(t, sessID2, unitID, bo, f.Type)
			return f
		}, session.ErrUnitInUse},
		{"unit charging", func() session.SignOnFacts { return factsFor(t, equipment.StatusCharging) }, session.ErrUnitNotAvailable},
		{"awaiting inspection, gate on", func() session.SignOnFacts {
			f := awaiting(t)
			f.Policy = policyWith(t, settingsOf(false, true))
			return f
		}, session.ErrInspectionRequired},
		{"associate on another unit", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.OfAssociate = activeSession(t, sessID2, otherID, ana, f.Type)
			return f
		}, session.ErrAssociateAlreadySignedOn},
		{"licence missing, no row", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Policy = policyWith(t, settingsOf(true, false))
			return f
		}, session.ErrLicenceMissing},
		{"licence missing, revoked", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Policy = policyWith(t, settingsOf(true, false))
			f.Licence = standing(t, licence.Revoked{Associate: ana, Qualification: reachQ, At: t0, Version: 2})
			return f
		}, session.ErrLicenceMissing},
		{"licence expired", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Policy = policyWith(t, settingsOf(true, false))
			f.Licence = standing(t, licence.Granted{Associate: ana, Qualification: reachQ, ValidFrom: t0.Add(-48 * hour), ValidUntil: t0.Add(2 * hour), Version: 1})
			return f
		}, session.ErrLicenceExpired},
		{"licence not yet valid", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Policy = policyWith(t, settingsOf(true, false))
			f.Licence = standing(t, licence.Granted{Associate: ana, Qualification: reachQ, ValidFrom: t0.Add(3 * hour), Version: 1})
			return f
		}, session.ErrLicenceNotYetValid},
		{"stale inspection", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Unit = unitIn(t, f.Type, unitID, equipment.StatusAvailable, stale)
			f.Policy = policyWith(t, settingsOf(false, true))
			return f
		}, session.ErrInspectionRequired},
		{"no inspection at all", func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Unit = unitIn(t, f.Type, unitID, equipment.StatusAvailable, time.Time{})
			f.Policy = policyWith(t, settingsOf(false, true))
			return f
		}, session.ErrInspectionRequired},
	}
	now := t0.Add(2 * hour)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.facts()
			before := unitVersion(f.Unit)
			s, d, err := session.SignOn(now, sessID, f)
			isErr(t, c.name, err, c.want)
			if s != nil || d.Existing != nil || d.LicenceChecked || d.InspectionChecked {
				t.Fatalf("a refusal returned a session or a decision: %v %+v", s, d)
			}
			if f.Unit != nil && (unitVersion(f.Unit) != before || f.Unit.PullEvents() != nil) {
				t.Fatal("a refusal changed the unit")
			}
		})
	}
}

func unitVersion(u *equipment.Unit) shared.Version {
	if u == nil {
		return 0
	}
	return u.Version()
}

func TestInspectionRequiredSaysUntilWhen(t *testing.T) {
	now := t0.Add(2 * hour)
	pass := t0.Add(-7 * hour) // fresh until t0 + 1h (8 hours), so stale at now
	f := factsFor(t, equipment.StatusAvailable)
	f.Unit = unitIn(t, f.Type, unitID, equipment.StatusAvailable, pass)
	f.Policy = policyWith(t, settingsOf(false, true))
	_, _, err := session.SignOn(now, sessID, f)
	var req *session.InspectionRequired
	if !errors.As(err, &req) || !req.HasPass || !req.ValidUntil.Equal(pass.Add(8*hour)) {
		t.Fatalf("err = %v (%+v), want an InspectionRequired with the end of the pass", err, req)
	}
	// An awaiting unit has no pass.
	g := awaiting(t)
	g.Policy = policyWith(t, settingsOf(false, true))
	_, _, err = session.SignOn(now, sessID, g)
	if !errors.As(err, &req) || req.HasPass || !req.ValidUntil.IsZero() {
		t.Fatalf("err = %v (%+v), want an InspectionRequired with no pass", err, req)
	}
	if req.Error() == "" {
		t.Fatal("empty message")
	}
}

// The pass is fresh strictly before pass + validity: at the limit it is stale.
func TestFreshnessBoundary(t *testing.T) {
	pass := t0
	f := factsFor(t, equipment.StatusAvailable)
	f.Unit = unitIn(t, f.Type, unitID, equipment.StatusAvailable, pass)
	f.Policy = policyWith(t, settingsOf(false, true))
	for _, c := range []struct {
		at   time.Time
		fine bool
	}{{pass.Add(8*hour - time.Nanosecond), true}, {pass.Add(8 * hour), false}, {pass.Add(8*hour + time.Nanosecond), false}, {pass, true}} {
		g := f
		g.Unit = unitIn(t, f.Type, unitID, equipment.StatusAvailable, pass)
		_, d, err := session.SignOn(c.at, sessID, g)
		if (err == nil) != c.fine || (err != nil && !errors.Is(err, session.ErrInspectionRequired)) || (err == nil && !d.InspectionChecked) {
			t.Errorf("at %v: %v %+v", c.at, err, d)
		}
	}
	// A longer validity moves the boundary.
	long := settingsOf(false, true)
	long.InspectionValidityHours = 24
	g := f
	g.Policy = policyWith(t, long)
	if _, _, err := session.SignOn(pass.Add(23*hour), sessID, g); err != nil {
		t.Fatalf("a 24 hour validity refused a pass 23 hours old: %v", err)
	}
}

func TestTypeWithoutLicenceOrCheckIsNeverGated(t *testing.T) {
	ty := aid(t)
	f := session.SignOnFacts{
		Unit: unitIn(t, ty, unitID, equipment.StatusAvailable, time.Time{}), Type: ty, Policy: policyWith(t, settingsOf(true, true)), Associate: ana,
	}
	s, d, err := session.SignOn(t0, sessID, f)
	if err != nil || s == nil || d.LicenceChecked || d.InspectionChecked {
		t.Fatalf("a mobile aid under a strict policy: %v %+v", err, d)
	}
}

func TestSameAssociateSameUnitIsOneSession(t *testing.T) {
	f := factsFor(t, equipment.StatusInUse)
	existing := activeSession(t, sessID2, unitID, ana, f.Type)
	f.OnUnit = existing
	// Even a licence that is gone and a policy that would refuse a new sign-on change nothing.
	f.Policy = policyWith(t, settingsOf(true, true))
	s, d, err := session.SignOn(t0.Add(hour), sessID, f)
	if err != nil || s != existing || !d.AlreadySignedOn() || d.Existing != existing || s.PullEvents() != nil || f.Unit.PullEvents() != nil || f.Unit.Version() != 3 {
		t.Fatalf("SignOn = %v %+v %v", s, d, err)
	}
}

func TestMalformedInputsAreRefusedFirst(t *testing.T) {
	now := t0.Add(hour)
	for name, c := range map[string]struct {
		mutate func(*session.SignOnFacts)
		id     string
		want   error
	}{
		"associate blank":                {func(f *session.SignOnFacts) { f.Associate = "" }, sessID, shared.ErrInvalidAssociateID},
		"associate untrimmed":            {func(f *session.SignOnFacts) { f.Associate = " ana" }, sessID, shared.ErrInvalidAssociateID},
		"station untrimmed":              {func(f *session.SignOnFacts) { f.Station = " PACK" }, sessID, shared.ErrInvalidStationID},
		"session id":                     {func(f *session.SignOnFacts) {}, "nope", shared.ErrInvalidSessionID},
		"malformed beats a missing unit": {func(f *session.SignOnFacts) { f.Unit = nil; f.Associate = "" }, sessID, shared.ErrInvalidAssociateID},
	} {
		t.Run(name, func(t *testing.T) {
			f := factsFor(t, equipment.StatusAvailable)
			c.mutate(&f)
			if _, _, err := session.SignOn(now, shared.SessionID(c.id), f); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if f.Unit != nil && f.Unit.Version() != 3 {
				t.Fatal("a refusal changed the unit")
			}
		})
	}
}

func TestInconsistentFactsAreNotARefusal(t *testing.T) {
	ty := truck(t)
	ended := endedSession(t, ty)
	for name, c := range map[string]struct {
		facts func() session.SignOnFacts
		want  error
	}{
		"no type":    {func() session.SignOnFacts { f := factsFor(t, equipment.StatusAvailable); f.Type = nil; return f }, equipment.ErrInvalidType},
		"other type": {func() session.SignOnFacts { f := factsFor(t, equipment.StatusAvailable); f.Type = aid(t); return f }, equipment.ErrTypeMismatch},
		"no policy":  {func() session.SignOnFacts { f := factsFor(t, equipment.StatusAvailable); f.Policy = nil; return f }, session.ErrInconsistentFacts},
		"policy of another site": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			p, _ := policy.Default("WH2")
			f.Policy = p
			return f
		}, session.ErrInconsistentFacts},
		"in use with no session": {func() session.SignOnFacts { return factsFor(t, equipment.StatusInUse) }, session.ErrInconsistentFacts},
		"in use, session of another unit": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusInUse)
			f.OnUnit = activeSession(t, sessID2, otherID, bo, ty)
			return f
		}, session.ErrInconsistentFacts},
		"in use, session ended": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusInUse)
			f.OnUnit = ended
			return f
		}, session.ErrInconsistentFacts},
		"available with a session on it": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.OnUnit = activeSession(t, sessID2, unitID, bo, ty)
			return f
		}, session.ErrInconsistentFacts},
		"associate's session is another associate's": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.OfAssociate = activeSession(t, sessID2, otherID, bo, ty)
			return f
		}, session.ErrInconsistentFacts},
		"associate's session is ended": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.OfAssociate = ended
			return f
		}, session.ErrInconsistentFacts},
		"associate's session is on this unit": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.OfAssociate = activeSession(t, sessID2, unitID, ana, ty)
			return f
		}, session.ErrInconsistentFacts},
		"licence of another associate": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Policy = policyWith(t, settingsOf(true, false))
			f.Licence = validLicence(t, bo)
			return f
		}, session.ErrInconsistentFacts},
		"licence of another qualification": {func() session.SignOnFacts {
			f := factsFor(t, equipment.StatusAvailable)
			f.Policy = policyWith(t, settingsOf(true, false))
			f.Licence = standing(t, licence.Granted{Associate: ana, Qualification: "other", ValidFrom: t0.Add(-hour), Version: 1})
			return f
		}, session.ErrInconsistentFacts},
	} {
		t.Run(name, func(t *testing.T) {
			f := c.facts()
			s, _, err := session.SignOn(t0.Add(hour), sessID, f)
			isErr(t, name, err, c.want)
			if s != nil || (f.Unit != nil && f.Unit.Version() != 3) {
				t.Fatal("a refusal changed something")
			}
		})
	}
}

// A licence copy that is of no use to a site that does not check is not consulted, even when it is wrong.
func TestLicenceIsNotLookedAtWhenTheCheckIsOff(t *testing.T) {
	f := factsFor(t, equipment.StatusAvailable)
	f.Licence = validLicence(t, bo)
	if _, _, err := session.SignOn(t0, sessID, f); err != nil {
		t.Fatalf("SignOn = %v", err)
	}
}
