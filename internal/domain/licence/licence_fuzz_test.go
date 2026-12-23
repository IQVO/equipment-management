package licence_test

import (
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/licence"
)

// FuzzRestoreStanding: never panics; an accepted snapshot restores to itself.
func FuzzRestoreStanding(f *testing.F) {
	f.Add("a", "reach-truck", int64(0), int64(3600), false, int64(0), int64(1))
	f.Add("a", "q", int64(0), int64(0), true, int64(5), int64(2))
	f.Add("", "q", int64(1), int64(-1), false, int64(1), int64(0))
	f.Fuzz(func(t *testing.T, assoc, qual string, from, until int64, revoked bool, at, version int64) {
		s := licence.StandingSnapshot{Associate: assoc, Qualification: qual, Revoked: revoked, Version: version}
		if from != 0 {
			s.ValidFrom = time.Unix(from, 0).UTC()
		}
		if until != 0 {
			u := time.Unix(until, 0).UTC()
			s.ValidUntil = &u
		}
		if at != 0 {
			a := time.Unix(at, 0).UTC()
			s.RevokedAt = &a
		}
		st, err := licence.Restore(s)
		if err != nil {
			return
		}
		if !same(st.Snapshot(), s) {
			t.Fatalf("Restore(%+v) = %+v", s, st.Snapshot())
		}
	})
}
