package session_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// FuzzRestoreSession: never panics; an accepted snapshot restores to itself and an ended one ended once, not before
// it started.
func FuzzRestoreSession(f *testing.F) {
	f.Add(sessID, unitID, "assoc-ana", "PACK-04", "equip:reach-truck", "ACTIVE", int64(0), "", int64(1), 1, 1600)
	f.Add(sessID, unitID, "assoc-ana", "", "equip:reach-truck", "ENDED", int64(3600), "OPERATOR", int64(2), 0, 0)
	f.Add("", "", "", " ", "", "", int64(-1), "BOGUS", int64(0), -1, -1)
	f.Fuzz(func(t *testing.T, id, unit, who, station, grant, status string, endOffset int64, reason string, version int64, positions, load int) {
		s := session.Snapshot{
			ID: id, UnitID: unit, Site: site, UnitCode: "RT-01", TypeCode: "reach-truck", AssociateID: who, StationID: station, Capabilities: []string{grant},
			Positions: positions, MaxLoadKg: load, Status: status, StartedAt: t0, EndedReason: reason, Version: version,
		}
		if endOffset != 0 {
			end := t0.Add(time.Duration(endOffset) * time.Second)
			s.EndedAt = &end
		}
		got, err := session.Restore(s)
		if err != nil {
			return
		}
		if !reflect.DeepEqual(got.Snapshot(), s) {
			t.Fatalf("Restore(%+v) = %+v", s, got.Snapshot())
		}
		if at, ended := got.EndedAt(); ended && (at.Before(got.StartedAt()) || got.Active()) {
			t.Fatalf("an accepted session ended at %v before it started or is still active: %+v", at, s)
		}
	})
}

// FuzzSignOnInputs: never panics on any associate, station or session id; a sign-on that succeeds is a valid,
// active session of that associate and puts the unit in use, and anything else changes nothing.
func FuzzSignOnInputs(f *testing.F) {
	f.Add("assoc-ana", "PACK-04", sessID)
	f.Add(" ", "\x00", "nope")
	f.Add("a", "", sessID)
	f.Fuzz(func(t *testing.T, who, station, id string) {
		ty := truck(t)
		u := unitIn(t, ty, unitID, equipment.StatusAvailable, t0)
		before := u.Version()
		s, _, err := session.SignOn(t0.Add(time.Hour), shared.SessionID(id), session.SignOnFacts{Unit: u, Type: ty, Policy: policyWith(t, settingsOf(false, false)), Associate: shared.AssociateID(who), Station: shared.StationID(station)})
		if err != nil {
			if s != nil || u.Version() != before || u.Status() != equipment.StatusAvailable {
				t.Fatalf("a refusal changed something: %v", err)
			}
			return
		}
		if !s.Active() || u.Status() != equipment.StatusInUse || u.Version() != before+1 || !s.Associate().Valid() || !s.ID().Valid() {
			t.Fatalf("SignOn = %+v, unit %s", s.Snapshot(), u.Status())
		}
		if back, err := session.Restore(s.Snapshot()); err != nil || !reflect.DeepEqual(back.Snapshot(), s.Snapshot()) {
			t.Fatalf("Restore(Snapshot(session)) = %v, %v", back, err)
		}
	})
}
