package session_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func TestSnapshotRoundTrip(t *testing.T) {
	active, _ := signedOn(t)
	ended, _ := signedOn(t)
	if _, err := ended.End(t0.Add(hour), session.ReasonSupervisor); err != nil {
		t.Fatal(err)
	}
	checkRoundTrip(t, active, ended, activeSession(t, sessID, unitID, ana, truck(t)))
	if snap := ended.Snapshot(); snap.EndedAt == nil || snap.EndedReason != "SUPERVISOR" || snap.Status != "ENDED" || snap.Version != 2 {
		t.Fatalf("ended snapshot = %+v", snap)
	}
	if snap := active.Snapshot(); snap.EndedAt != nil || snap.EndedReason != "" || snap.StationID != "PACK-04" || snap.Positions != 1 || snap.MaxLoadKg != 1600 || len(snap.Capabilities) != 3 {
		t.Fatalf("active snapshot = %+v", snap)
	}
}

func TestRestoreChecksEveryInvariant(t *testing.T) {
	ty := truck(t)
	good := activeSession(t, sessID, unitID, ana, ty).Snapshot()
	end := t0.Add(hour)
	goodEnded := good
	goodEnded.Status, goodEnded.EndedAt, goodEnded.EndedReason, goodEnded.Version = "ENDED", &end, "OPERATOR", 2
	zero, before := time.Time{}, t0.Add(-time.Second)
	for name, c := range map[string]struct {
		base   session.Snapshot
		mutate func(*session.Snapshot)
		cause  error
	}{
		"bad id":                     {good, func(s *session.Snapshot) { s.ID = "x" }, shared.ErrInvalidSessionID},
		"bad unit id":                {good, func(s *session.Snapshot) { s.UnitID = "x" }, shared.ErrInvalidUnitID},
		"bad site":                   {good, func(s *session.Snapshot) { s.Site = "" }, shared.ErrInvalidSiteCode},
		"bad unit code":              {good, func(s *session.Snapshot) { s.UnitCode = "" }, shared.ErrInvalidUnitCode},
		"bad type code":              {good, func(s *session.Snapshot) { s.TypeCode = "A" }, shared.ErrInvalidTypeCode},
		"bad associate":              {good, func(s *session.Snapshot) { s.AssociateID = " " }, shared.ErrInvalidAssociateID},
		"bad station":                {good, func(s *session.Snapshot) { s.StationID = " x" }, shared.ErrInvalidStationID},
		"no status":                  {good, func(s *session.Snapshot) { s.Status = "" }, nil},
		"no start":                   {good, func(s *session.Snapshot) { s.StartedAt = zero }, nil},
		"active, version 2":          {good, func(s *session.Snapshot) { s.Version = 2 }, nil},
		"active, an end":             {good, func(s *session.Snapshot) { s.EndedAt = &end }, nil},
		"active, a reason":           {good, func(s *session.Snapshot) { s.EndedReason = "OPERATOR" }, nil},
		"ended, version 1":           {goodEnded, func(s *session.Snapshot) { s.Version = 1 }, nil},
		"ended, no end":              {goodEnded, func(s *session.Snapshot) { s.EndedAt = nil }, nil},
		"ended, zero end":            {goodEnded, func(s *session.Snapshot) { s.EndedAt = &zero }, nil},
		"ended before start":         {goodEnded, func(s *session.Snapshot) { s.EndedAt = &before }, nil},
		"ended, no reason":           {goodEnded, func(s *session.Snapshot) { s.EndedReason = "" }, nil},
		"ended, bad reason":          {goodEnded, func(s *session.Snapshot) { s.EndedReason = "BOGUS" }, nil},
		"no grants":                  {good, func(s *session.Snapshot) { s.Capabilities = nil }, nil},
		"no equip grant":             {good, func(s *session.Snapshot) { s.Capabilities = []string{"access:LIFT_HIGH"} }, nil},
		"another type's equip grant": {good, func(s *session.Snapshot) { s.Capabilities = []string{"equip:other"} }, nil},
		"bad grant":                  {good, func(s *session.Snapshot) { s.Capabilities = []string{"equip:reach-truck", "nope"} }, nil},
		"duplicate grant":            {good, func(s *session.Snapshot) { s.Capabilities = []string{"equip:reach-truck", "equip:reach-truck"} }, nil},
		"load out of range":          {good, func(s *session.Snapshot) { s.MaxLoadKg = 100001 }, nil},
		"negative positions":         {good, func(s *session.Snapshot) { s.Positions = -1 }, nil},
		"too many positions":         {good, func(s *session.Snapshot) { s.Positions = 65 }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := c.base
			s.Capabilities = append([]string(nil), c.base.Capabilities...)
			c.mutate(&s)
			_, err := session.Restore(s)
			if !errors.Is(err, session.ErrInvalidSnapshot) || (c.cause != nil && !errors.Is(err, c.cause)) {
				t.Fatalf("Restore = %v, want ErrInvalidSnapshot wrapping %v", err, c.cause)
			}
		})
	}
	// An ended session at its own start instant is fine: a session may end the moment it begins.
	atStart := goodEnded
	atStart.EndedAt = &t0
	if _, err := session.Restore(atStart); err != nil {
		t.Fatalf("a session ended at its start was refused: %v", err)
	}
	if _, err := session.Restore(goodEnded); err != nil {
		t.Fatal(err)
	}
}

func checkRoundTrip(t *testing.T, sessions ...*session.Session) {
	t.Helper()
	for _, s := range sessions {
		back, err := session.Restore(s.Snapshot())
		if err != nil || !reflect.DeepEqual(back.Snapshot(), s.Snapshot()) || back.PullEvents() != nil {
			t.Fatalf("Restore(Snapshot) = %+v, %v; want %+v", back, err, s.Snapshot())
		}
	}
}
