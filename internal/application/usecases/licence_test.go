package usecases_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/licence"
)

func grantIn(who, q string, v int64, from time.Time, until time.Time) usecases.GrantInput {
	return usecases.GrantInput{AssociateID: who, Qualification: q, ValidFrom: from, ValidUntil: until, Version: v}
}

// Applying events: the highest version wins, in any order and under redelivery, and a revoke that arrives first is a
// tombstone a lower grant cannot lift.
func TestApplyingLicenceEventsIsOrderInsensitiveAndIdempotent(t *testing.T) {
	ctx := context.Background()
	hour := time.Hour
	events := map[int]func(*fixture) string{
		1: func(f *fixture) string {
			return outcomeOf(f)(f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 1, t0.Add(-hour), time.Time{})))
		},
		2: func(f *fixture) string {
			return outcomeOf(f)(f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0, Version: 2}))
		},
		3: func(f *fixture) string {
			return outcomeOf(f)(f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 3, t0.Add(-hour), t0.Add(24*hour))))
		},
	}
	for order, want := range map[string][]string{
		"1 2 3": {"APPLIED", "APPLIED", "APPLIED"},
		"3 2 1": {"APPLIED", "STALE_IGNORED", "STALE_IGNORED"},
		"2 1 3": {"TOMBSTONED", "STALE_IGNORED", "APPLIED"},
		"3 3 3": {"APPLIED", "STALE_IGNORED", "STALE_IGNORED"},
	} {
		f := newFixture(t)
		var got []string
		for _, c := range strings.Fields(order) {
			got = append(got, events[int(c[0]-'0')](f))
		}
		if !equalStrings(got, want) {
			t.Errorf("order %s: outcomes %v, want %v", order, got, want)
		}
		if st, err := f.store.Licences().Get(ctx, "A-1", "reach-truck"); err != nil || st.Version() != 3 || st.Revoked() {
			t.Errorf("order %s: the standing is %+v, %v; want the version 3 grant", order, st, err)
		}
	}
	f := newFixture(t)
	if got, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0, Version: 2}); err != nil || got.Outcome != "TOMBSTONED" {
		t.Fatalf("a revoke of a key never seen = %+v, %v", got, err)
	}
	if got, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 1, t0.Add(-hour), time.Time{})); err != nil || got.Outcome != "STALE_IGNORED" {
		t.Fatalf("a grant under the tombstone = %+v, %v", got, err)
	}
	if st, _ := f.store.Licences().Get(ctx, "A-1", "reach-truck"); !st.Revoked() || st.Version() != 2 {
		t.Fatalf("the tombstone was lifted: %+v", st.Snapshot())
	}
}

// outcomeOf reads the outcome of an application, which must have succeeded: outcomeOf(f)(f.svc.ApplyLicenceGrant(...)).
func outcomeOf(f *fixture) func(views.LicenceAppliedView, error) string {
	return func(v views.LicenceAppliedView, err error) string {
		f.must(err)
		return v.Outcome
	}
}

// The first applied event is what makes the feed live; an event that changed nothing does not, and neither does a
// refused one.
func TestOnlyAnAppliedEventMakesTheFeedLive(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, ok, _ := f.store.Feed().LastAppliedAt(ctx); ok {
		t.Fatal("a feed that never delivered is live")
	}
	_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 0, t0, time.Time{}))
	wantSlug(t, "version below one", err, "invalid-licence-event")
	if _, ok, _ := f.store.Feed().LastAppliedAt(ctx); ok {
		t.Fatal("a refused event made the feed live")
	}
	f.clock.Advance(time.Hour)
	f.grant("A-1", "reach-truck", 5, time.Time{})
	first, ok, _ := f.store.Feed().LastAppliedAt(ctx)
	if !ok || !first.Equal(t0.Add(time.Hour)) {
		t.Fatalf("the feed's last applied = %v, %v", first, ok)
	}
	f.clock.Advance(time.Hour)
	if got, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 4, t0, time.Time{})); err != nil || got.Outcome != "STALE_IGNORED" {
		t.Fatalf("a stale grant = %+v, %v", got, err)
	}
	if at, _, _ := f.store.Feed().LastAppliedAt(ctx); !at.Equal(first) {
		t.Fatalf("a stale event moved the feed's record to %v", at)
	}
	f.clock.Advance(time.Hour)
	f.grant("A-2", "reach-truck", 1, time.Time{})
	if at, _, _ := f.store.Feed().LastAppliedAt(ctx); !at.Equal(t0.Add(3 * time.Hour)) {
		t.Fatalf("an applied event did not move the feed's record: %v", at)
	}
}

func TestLicenceEventRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"malformed associate": func() error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn(" ", "reach-truck", 1, t0, time.Time{}))
			return err
		},
		"malformed qualification": func() error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "", 1, t0, time.Time{}))
			return err
		},
		"no start": func() error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 1, time.Time{}, time.Time{}))
			return err
		},
		"ends before it starts": func() error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 1, t0, t0.Add(-time.Hour)))
			return err
		},
		"revoke without an instant": func() error {
			_, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", Version: 1})
			return err
		},
		"revoke of version zero": func() error {
			_, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0})
			return err
		},
	} {
		err := call()
		isErr(t, name, err, licence.ErrInvalidEvent)
		wantSlug(t, name, err, "invalid-licence-event")
		if p, _ := usecases.Describe(err); !p.Final {
			t.Errorf("%s: a malformed event is final", name)
		}
	}
	if got := f.events(); len(got) != 0 {
		t.Fatalf("refusals raised %v", got)
	}
	if groups := f.store.LockOrders(); len(groups) != 0 {
		t.Fatalf("a malformed event opened a unit of work that took locks: %+v", groups)
	}
}

// licenceSession has a truck type that names the reach-truck licence, a site checking licences and A-1 signed on.
func licenceSession(t *testing.T) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.licenceFeedLive()
	_, err := f.sitePolicy(true, false, 8, 12)
	f.must(err)
	f.grant("A-1", "reach-truck", 1, time.Time{})
	on, err := f.signOnAs("RT-01", "A-1")
	f.must(err)
	f.events()
	return f, on.Session.ID
}

// A revoke ends the session of the associate on a unit whose type needs that licence, in the same unit of work:
// SignedOff with LICENCE_REVOKED, then the unit's change.
func TestARevokeEndsTheSessionItBreaks(t *testing.T) {
	f, id := licenceSession(t)
	ctx := context.Background()
	got, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0, Version: 2})
	f.must(err)
	if got.Outcome != "APPLIED" || got.EndedSessionID != id {
		t.Fatalf("revoke = %+v, want it to have ended %s", got, id)
	}
	s, _ := f.svc.GetSession(ctx, id)
	if s.Status != "ENDED" || s.EndedReason != "LICENCE_REVOKED" {
		t.Fatalf("the session = %+v", s)
	}
	if u, _ := f.svc.GetUnit(ctx, site, "RT-01"); u.Status != "AVAILABLE" {
		t.Fatalf("the unit = %+v", u)
	}
	sameStrings(t, "events", f.events(), []string{"SignedOff", "AvailabilityChanged"})
	assertLockOrder(t, f.store)
	// A redelivery changes nothing.
	again, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0, Version: 2})
	if err != nil || again.Outcome != "STALE_IGNORED" || again.EndedSessionID != "" {
		t.Fatalf("redelivery = %+v, %v", again, err)
	}
	sameStrings(t, "events after the redelivery", f.events(), nil)
}

// A grant whose window is already over, or has not begun, ends the session as the sign-on would have refused it.
func TestAGrantThatNoLongerCoversNowEndsTheSession(t *testing.T) {
	for name, c := range map[string]struct {
		from, until time.Time
		reason      string
	}{
		"the window ended":    {t0.Add(-2 * time.Hour), t0.Add(-time.Minute), "LICENCE_EXPIRED"},
		"ends exactly now":    {t0.Add(-2 * time.Hour), t0, "LICENCE_EXPIRED"},
		"the window begins":   {t0.Add(time.Hour), time.Time{}, "LICENCE_REVOKED"},
		"a window that holds": {t0.Add(-2 * time.Hour), t0.Add(time.Hour), ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, id := licenceSession(t)
			got, err := f.svc.ApplyLicenceGrant(context.Background(), grantIn("A-1", "reach-truck", 2, c.from, c.until))
			f.must(err)
			s, _ := f.svc.GetSession(context.Background(), id)
			if c.reason == "" {
				if got.EndedSessionID != "" || s.Status != "ACTIVE" {
					t.Fatalf("a window that holds ended the session: %+v %+v", got, s)
				}
				return
			}
			if got.EndedSessionID != id || s.EndedReason != c.reason {
				t.Fatalf("grant = %+v, session %+v, want it ended for %s", got, s, c.reason)
			}
		})
	}
}

// What a licence change does not touch: a site that does not check licences, a unit of a type with another
// qualification, another associate, an associate on no unit, and an event that changed nothing.
func TestALicenceChangeEndsOnlyWhatItBreaks(t *testing.T) {
	ctx := context.Background()
	revoke := func(f *fixture, who, q string, v int64) {
		_, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: who, Qualification: q, At: t0, Version: v})
		f.must(err)
	}
	t.Run("the site does not check licences", func(t *testing.T) {
		f, id := licenceSession(t)
		_, err := f.sitePolicy(false, false, 8, 12)
		f.must(err)
		revoke(f, "A-1", "reach-truck", 2)
		if s, _ := f.svc.GetSession(ctx, id); s.Status != "ACTIVE" {
			t.Fatalf("the session = %+v", s)
		}
	})
	t.Run("another qualification", func(t *testing.T) {
		f, id := licenceSession(t)
		revoke(f, "A-1", "forklift", 1)
		if s, _ := f.svc.GetSession(ctx, id); s.Status != "ACTIVE" {
			t.Fatalf("the session = %+v", s)
		}
	})
	t.Run("another associate", func(t *testing.T) {
		f, id := licenceSession(t)
		revoke(f, "A-2", "reach-truck", 1)
		if s, _ := f.svc.GetSession(ctx, id); s.Status != "ACTIVE" {
			t.Fatalf("the session = %+v", s)
		}
	})
	t.Run("a type that names no licence", func(t *testing.T) {
		f := newFixture(t)
		_, err := f.svc.DefineType(ctx, cartInput())
		f.must(err)
		f.register("C-01", "picking-cart")
		f.licenceFeedLive()
		_, err = f.sitePolicy(true, false, 8, 12)
		f.must(err)
		on := f.signOn("C-01")
		revoke(f, "op-C-01", "reach-truck", 1)
		if s, _ := f.svc.GetSession(ctx, on.Session.ID); s.Status != "ACTIVE" {
			t.Fatalf("the session = %+v", s)
		}
	})
	t.Run("an associate who is signed on nowhere", func(t *testing.T) {
		f, id := licenceSession(t)
		revoke(f, "A-3", "reach-truck", 1)
		if s, _ := f.svc.GetSession(ctx, id); s.Status != "ACTIVE" {
			t.Fatalf("the session = %+v", s)
		}
		sameStrings(t, "events", f.events(), nil)
	})
	t.Run("a session that ended already", func(t *testing.T) {
		f, id := licenceSession(t)
		_, err := f.svc.SignOff(ctx, id, "")
		f.must(err)
		f.events()
		revoke(f, "A-1", "reach-truck", 2)
		sameStrings(t, "events", f.events(), nil)
	})
}
