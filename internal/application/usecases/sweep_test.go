package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// The sweep ends the sessions that reached the site's cap with SESSION_EXPIRED, makes their units available and
// raises each end then the unit's change.
func TestTheSweepEndsASessionAtTheCap(t *testing.T) {
	f, id := signedOnFixture(t) // the default cap is 12 hours
	ctx := context.Background()
	f.clock.Advance(12*time.Hour - time.Nanosecond)
	if got, err := f.svc.SweepSessions(ctx, 0); err != nil || got.Ended != 0 || got.Failed != 0 {
		t.Fatalf("a nanosecond before the cap: %+v, %v", got, err)
	}
	sameStrings(t, "events before the cap", f.events(), nil)
	f.clock.Advance(time.Nanosecond)
	got, err := f.svc.SweepSessions(ctx, 0)
	if err != nil || got.Ended != 1 || got.Failed != 0 {
		t.Fatalf("at the cap: %+v, %v", got, err)
	}
	if s, _ := f.svc.GetSession(ctx, id); s.Status != "ENDED" || s.EndedReason != "SESSION_EXPIRED" || !s.EndedAt.Equal(t0.Add(12*time.Hour)) {
		t.Fatalf("the session = %+v", s)
	}
	if u, _ := f.svc.GetUnit(ctx, site, "RT-01"); u.Status != "AVAILABLE" || u.Version != 3 {
		t.Fatalf("the unit = %+v", u)
	}
	sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged"})
	assertLockOrder(t, f.store)
	// A second pass, or a second replica, finds nothing to do.
	if got, err := f.svc.SweepSessions(ctx, 0); err != nil || got.Ended != 0 {
		t.Fatalf("second pass: %+v, %v", got, err)
	}
	sameStrings(t, "events after the second pass", f.events(), nil)
}

// The cap is the site's own: each site is swept against its policy, and the default stands where none was stored.
func TestTheSweepUsesEachSitesCap(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	_, err := f.sitePolicy(false, false, 8, 2)
	f.must(err)
	short := f.signOn("RT-01")
	other, err := f.svc.RegisterUnit(ctx, "WH2", "RT-01", "reach-truck")
	f.must(err)
	long, err := f.svc.SignOn(ctx, usecases.SignOnInput{Site: "WH2", UnitCode: other.Code, AssociateID: "op-wh2"})
	f.must(err)
	f.events()
	f.clock.Advance(3 * time.Hour)
	got, err := f.svc.SweepSessions(ctx, 0)
	if err != nil || got.Ended != 1 {
		t.Fatalf("after three hours: %+v, %v", got, err)
	}
	if s, _ := f.svc.GetSession(ctx, short.Session.ID); s.Status != "ENDED" {
		t.Fatalf("the 2 hour site's session = %+v", s)
	}
	if s, _ := f.svc.GetSession(ctx, long.Session.ID); s.Status != "ACTIVE" {
		t.Fatalf("the default site's session = %+v", s)
	}
	f.clock.Advance(9 * time.Hour)
	if got, _ := f.svc.SweepSessions(ctx, 0); got.Ended != 1 {
		t.Fatalf("at twelve hours: %+v", got)
	}
}

// A pass ends at most the limit, oldest first, and the next pass takes the rest.
func TestTheSweepEndsAtMostItsLimitOldestFirst(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.withTruckType()
	var ids []string
	for n := 1; n <= 5; n++ {
		code := fmt.Sprintf("RT-%d", n)
		f.register(code, "reach-truck")
		ids = append(ids, f.signOn(code).Session.ID)
		f.clock.Advance(time.Minute)
	}
	f.clock.Advance(13 * time.Hour)
	f.events()
	got, err := f.svc.SweepSessions(ctx, 2)
	if err != nil || got.Ended != 2 {
		t.Fatalf("first pass: %+v, %v", got, err)
	}
	for i, id := range ids {
		s, _ := f.svc.GetSession(ctx, id)
		if ended := s.Status == "ENDED"; ended != (i < 2) {
			t.Fatalf("session %d ended = %v after the first pass of two", i, ended)
		}
	}
	if got, _ := f.svc.SweepSessions(ctx, 10); got.Ended != 3 {
		t.Fatalf("second pass: %+v", got)
	}
	sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged", "SignedOff", "AvailabilityChanged", "SignedOff", "AvailabilityChanged", "SignedOff", "AvailabilityChanged", "SignedOff", "AvailabilityChanged"})
}

func TestTheSweepRefusesALimitOutOfRange(t *testing.T) {
	f := newFixture(t)
	for _, limit := range []int{-1, 501} {
		_, err := f.svc.SweepSessions(context.Background(), limit)
		wantSlug(t, fmt.Sprint(limit), err, "invalid-query")
	}
}

// A pass over a store with no active session does nothing and says so.
func TestTheSweepOfAnEmptyStoreDoesNothing(t *testing.T) {
	f := newFixture(t)
	if got, err := f.svc.SweepSessions(context.Background(), 0); err != nil || got.Ended != 0 || got.Failed != 0 {
		t.Fatalf("SweepSessions = %+v, %v", got, err)
	}
}

// The sweep reads its candidates without a lock and checks them again under it: a candidate that is no longer due
// when its unit and session are locked is left alone, however it became so.
func TestTheSweepLeavesACandidateThatIsNoLongerDue(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	f.clock.Advance(13 * time.Hour)
	// A site that raises its cap between the read of the candidates and their locks.
	f.svc = usecases.NewService(usecases.Deps{
		Types: f.store.Types(), Units: f.store.Units(), Templates: f.store.Templates(), Inspections: f.store.Inspections(), Policies: f.store.Policies(),
		Sessions: afterListing{f.store.Sessions(), func() { _, err := f.sitePolicy(false, false, 8, 24); f.must(err) }}, Licences: f.store.Licences(),
		Feed: f.store.Feed(), UoW: f.store, Clock: f.clock, Ids: f.ids, Events: f.store,
	})
	got, err := f.svc.SweepSessions(ctx, 0)
	if err != nil || got.Ended != 0 || got.Failed != 0 {
		t.Fatalf("SweepSessions = %+v, %v", got, err)
	}
	if s, _ := f.svc.GetSession(ctx, id); s.Status != "ACTIVE" {
		t.Fatalf("a session no longer due was ended: %+v", s)
	}
	sameStrings(t, "events", f.events(), nil)
}

// A session that is signed off between the read of the candidates and the locks is not ended again.
func TestTheSweepLeavesACandidateThatEndedMeanwhile(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	f.clock.Advance(13 * time.Hour)
	f.svc = usecases.NewService(usecases.Deps{
		Types: f.store.Types(), Units: f.store.Units(), Templates: f.store.Templates(), Inspections: f.store.Inspections(), Policies: f.store.Policies(),
		Sessions: afterListing{f.store.Sessions(), func() { _, err := f.svc.SignOff(ctx, id, "SUPERVISOR"); f.must(err) }}, Licences: f.store.Licences(),
		Feed: f.store.Feed(), UoW: f.store, Clock: f.clock, Ids: f.ids, Events: f.store,
	})
	f.events()
	got, err := f.svc.SweepSessions(ctx, 0)
	if err != nil || got.Ended != 0 || got.Failed != 0 {
		t.Fatalf("SweepSessions = %+v, %v", got, err)
	}
	if s, _ := f.svc.GetSession(ctx, id); s.EndedReason != "SUPERVISOR" {
		t.Fatalf("the sweep changed the supervisor's end: %+v", s)
	}
}

// A pass opens a unit of work for the sessions that are due only: the ones that are not stay unread.
func TestTheSweepLocksOnlyTheSessionsThatAreDue(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.register("RT-02", "reach-truck")
	f.signOn("RT-01")
	f.clock.Advance(10 * time.Hour)
	f.signOn("RT-02")
	f.clock.Advance(3 * time.Hour) // RT-01 is 13 hours old, RT-02 three
	f.store.ResetLockOrders()
	got, err := f.svc.SweepSessions(context.Background(), 0)
	f.must(err)
	if groups := f.store.LockOrders(); got.Ended != 1 || len(groups) != 1 {
		t.Fatalf("ended %d with %d units of work taking locks, want 1 and 1", got.Ended, len(groups))
	}
}

// A candidate that cannot be ended is counted and the errors come back, with the sessions that did end.
func TestTheSweepCountsWhatItCouldNotEnd(t *testing.T) {
	for step := 1; ; step++ {
		f, inj := faulty(t)
		f.withTruckType()
		f.register("RT-01", "reach-truck")
		f.signOn("RT-01")
		f.clock.Advance(13 * time.Hour)
		inj.calls, inj.failAt = 0, step
		got, err := f.svc.SweepSessions(context.Background(), 0)
		if inj.calls < step {
			if err != nil || got.Ended != 1 || got.Failed != 0 {
				t.Fatalf("a pass with no fault = %+v, %v", got, err)
			}
			return
		}
		if !errors.Is(err, errInjected) || got.Ended != 0 {
			t.Fatalf("a fault at port call %d answered %+v, %v", step, got, err)
		}
		if step > 1 && got.Failed != 1 {
			t.Fatalf("a fault at port call %d counted %d failures, want 1", step, got.Failed)
		}
	}
}

// afterListing runs a hook right after the sweep read its candidates, as another writer would between the read and
// the locks.
type afterListing struct {
	ports.SessionRepo
	hook func()
}

func (r afterListing) ListActive(ctx context.Context, f repository.ActiveFilter) ([]*session.Session, error) {
	got, err := r.SessionRepo.ListActive(ctx, f)
	r.hook()
	return got, err
}
