package usecases_test

import (
	"context"
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// Every command that raises a session event and the unit's change raises them at the SAME unit version, whichever way
// the session started or ended: the events are keyed by the unit and a consumer orders them by this number.
func TestSessionEventsAndTheUnitsChangeCarryTheSameUnitVersion(t *testing.T) {
	ctx := context.Background()
	for name, run := range map[string]func(f *fixture, id string){
		"sign-off":   func(f *fixture, id string) { _, err := f.svc.SignOff(ctx, id, "OPERATOR"); f.must(err) },
		"forced end": func(f *fixture, id string) { _, err := f.svc.EndSession(ctx, id, "SESSION_EXPIRED"); f.must(err) },
		"taken out of service": func(f *fixture, _ string) {
			_, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR")
			f.must(err)
		},
		"defect report": func(f *fixture, _ string) { _, err := f.svc.ReportDefect(ctx, site, "RT-01"); f.must(err) },
	} {
		t.Run(name, func(t *testing.T) {
			f, id := signedOnFixture(t)
			run(f, id)
			evs := f.store.Appended()
			off, change := evs[len(evs)-2].(session.SignedOff), evs[len(evs)-1].(equipment.AvailabilityChanged)
			u, err := f.svc.GetUnit(ctx, site, "RT-01")
			f.must(err)
			if int64(off.UnitVersion) != u.Version || off.UnitVersion != change.Version || off.Version != 2 {
				t.Fatalf("SignedOff unit version %d (session version %d), AvailabilityChanged %d, stored unit %d", off.UnitVersion, off.Version, change.Version, u.Version)
			}
		})
	}
	t.Run("sign-on", func(t *testing.T) {
		f, _ := signedOnFixture(t)
		evs := f.store.Appended()
		on := evs[len(evs)-2].(session.SignedOn)
		change := evs[len(evs)-1].(equipment.AvailabilityChanged)
		u, err := f.svc.GetUnit(ctx, site, "RT-01")
		f.must(err)
		if int64(on.UnitVersion) != u.Version || on.UnitVersion != change.Version || on.Version != 1 {
			t.Fatalf("SignedOn unit version %d (session version %d), AvailabilityChanged %d, stored unit %d", on.UnitVersion, on.Version, change.Version, u.Version)
		}
	})
}
