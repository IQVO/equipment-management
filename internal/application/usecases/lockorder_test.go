package usecases_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// locksOf runs fn and returns the locking reads of the one unit of work it made, as "rank kind" words; the twin
// records them in the order they were made.
func locksOf(t *testing.T, f *fixture, fn func()) []string {
	t.Helper()
	f.store.ResetLockOrders()
	fn()
	groups := f.store.LockOrders()
	if len(groups) != 1 {
		t.Fatalf("%d units of work took locks, want 1: %+v", len(groups), groups)
	}
	var out []string
	for _, l := range groups[0] {
		out = append(out, fmt.Sprintf("%s %s", [...]string{"type", "licence", "unit", "session"}[l.Rank], l.Kind))
	}
	return out
}

// lockWorld has three reach trucks at a site that checks licences and A-1, A-2 and A-3 licensed for them.
func lockWorld(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.withTruckType()
	for _, code := range []string{"RT-01", "RT-02", "RT-03"} {
		f.register(code, "reach-truck")
	}
	f.licenceFeedLive()
	_, err := f.sitePolicy(true, false, 8, 12)
	f.must(err)
	for _, who := range []string{"A-1", "A-2", "A-3"} {
		f.grant(who, "reach-truck", 1, time.Time{})
	}
	return f
}

// Every command takes its locks in the order of ADR 0004: licence copy, then unit, then session. The twin records them.
func TestEachCommandTakesItsLocksInTheDesignsOrder(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		setup func(f *fixture) // not measured
		do    func(f *fixture) error
		want  []string
	}{
		{"sign on, the site checks licences", func(*fixture) {}, func(f *fixture) error { _, err := f.signOnAs("RT-01", "A-1"); return err }, []string{"licence share", "unit update"}},
		{"sign on, the site does not check licences", func(f *fixture) {
			_, err := f.sitePolicy(false, false, 8, 12)
			f.must(err)
		}, func(f *fixture) error { _, err := f.signOnAs("RT-01", "A-1"); return err }, []string{"unit update"}},
		{"sign on again", func(f *fixture) { f.signOnAs("RT-01", "A-1") }, func(f *fixture) error { _, err := f.signOnAs("RT-01", "A-1"); return err }, []string{"licence share", "unit update"}},
		{"sign off", func(f *fixture) { f.signOnAs("RT-01", "A-1") }, func(f *fixture) error { _, err := f.svc.SignOff(ctx, memory.SeqSessionID(1).String(), ""); return err }, []string{"unit update", "session update"}},
		{"a forced end", func(f *fixture) { f.signOnAs("RT-01", "A-1") }, func(f *fixture) error {
			_, err := f.svc.EndSession(ctx, memory.SeqSessionID(1).String(), "LICENCE_EXPIRED")
			return err
		}, []string{"unit update", "session update"}},
		{"a unit in use taken out of service", func(f *fixture) { f.signOnAs("RT-01", "A-1") }, func(f *fixture) error {
			_, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR")
			return err
		}, []string{"unit update", "session update"}},
		{"a defect report", func(f *fixture) { f.signOnAs("RT-01", "A-1") }, func(f *fixture) error { _, err := f.svc.ReportDefect(ctx, site, "RT-01"); return err }, []string{"unit update", "session update"}},
		{"a revoke that ends a session", func(f *fixture) { f.signOnAs("RT-01", "A-1") }, func(f *fixture) error {
			_, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0, Version: 2})
			return err
		}, []string{"licence update", "unit update", "session update"}},
		{"a grant for nobody on a unit", func(*fixture) {}, func(f *fixture) error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-9", "reach-truck", 1, t0, time.Time{}))
			return err
		}, []string{"licence update"}},
		{"the sweep, one session", func(f *fixture) { f.signOnAs("RT-01", "A-1"); f.clock.Advance(13 * time.Hour) }, func(f *fixture) error {
			_, err := f.svc.SweepSessions(ctx, 0)
			return err
		}, []string{"unit update", "session update"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := lockWorld(t)
			c.setup(f)
			var err error
			got := locksOf(t, f, func() { err = c.do(f) })
			f.must(err)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("locks = %v, want %v", got, c.want)
			}
			assertLockOrder(t, f.store)
		})
	}
}
