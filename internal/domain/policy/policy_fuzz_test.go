package policy_test

import (
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/policy"
)

// FuzzRestorePolicy: never panics; an accepted snapshot restores to itself and holds hours inside their range.
func FuzzRestorePolicy(f *testing.F) {
	f.Add("WH1", false, false, 8, 12, int64(0))
	f.Add("WH1", true, true, 24, 1, int64(7))
	f.Add("", true, false, 0, 25, int64(-1))
	f.Fuzz(func(t *testing.T, site string, licence, gate bool, validity, cap int, version int64) {
		s := policy.Snapshot{Site: site, LicenceCheck: licence, PreUseGate: gate, InspectionValidityHours: validity, SessionMaxHours: cap, Version: version}
		p, err := policy.Restore(s)
		if err != nil {
			return
		}
		if !p.Settings().Valid() || !reflect.DeepEqual(p.Snapshot(), s) {
			t.Fatalf("Restore(%+v) = %+v", s, p.Snapshot())
		}
	})
}
