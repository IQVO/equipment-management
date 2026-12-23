package licence_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

var (
	t0   = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	hour = time.Hour
)

const (
	ana   = "assoc-ana"
	reach = "reach-truck"
)

func granted(version int64, from, until time.Time) licence.Granted {
	return licence.Granted{Associate: ana, Qualification: reach, ValidFrom: from, ValidUntil: until, Version: shared.Version(version)}
}

func revoked(version int64, at time.Time) licence.Revoked {
	return licence.Revoked{Associate: ana, Qualification: reach, At: at, Version: shared.Version(version)}
}

func apply(t *testing.T, cur *licence.Standing, ev licence.Event) (*licence.Standing, licence.Outcome) {
	t.Helper()
	s, out, err := licence.Apply(cur, ev)
	if err != nil {
		t.Fatalf("Apply(%+v): %v", ev, err)
	}
	return &s, out
}

func TestDecide(t *testing.T) {
	now := t0.Add(10 * hour)
	cases := []struct {
		name string
		ev   licence.Event
		want licence.Verdict
	}{
		{"valid, open-ended", granted(1, t0, time.Time{}), licence.Valid},
		{"valid, until later", granted(1, t0, now.Add(time.Second)), licence.Valid},
		{"valid from exactly now", granted(1, now, time.Time{}), licence.Valid},
		{"not yet valid", granted(1, now.Add(time.Second), time.Time{}), licence.NotYetValid},
		{"expired exactly now", granted(1, t0, now), licence.Expired},
		{"expired earlier", granted(1, t0, now.Add(-time.Second)), licence.Expired},
		{"revoked", revoked(2, t0), licence.Missing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _ := apply(t, nil, c.ev)
			if got := licence.Decide(s, now); got != c.want {
				t.Fatalf("Decide = %s, want %s", got, c.want)
			}
		})
	}
	if got := licence.Decide(nil, now); got != licence.Missing {
		t.Fatalf("Decide(no row) = %s, want MISSING", got)
	}
}

func TestApplyOutcomes(t *testing.T) {
	g1, _ := apply(t, nil, granted(1, t0, time.Time{}))
	tomb, _ := apply(t, nil, revoked(5, t0))
	for _, c := range []struct {
		name        string
		cur         *licence.Standing
		ev          licence.Event
		want        licence.Outcome
		revoked     bool
		wantVersion shared.Version
		wantVerdict licence.Verdict
	}{
		{"first grant", nil, granted(1, t0, time.Time{}), licence.Applied, false, 1, licence.Valid},
		{"revoke of an unseen key is a tombstone", nil, revoked(5, t0), licence.Tombstoned, true, 5, licence.Missing},
		{"lower grant after a tombstone", tomb, granted(4, t0, time.Time{}), licence.StaleIgnored, true, 5, licence.Missing},
		{"equal grant after a tombstone", tomb, granted(5, t0, time.Time{}), licence.StaleIgnored, true, 5, licence.Missing},
		{"higher grant after a tombstone grants again", tomb, granted(6, t0, time.Time{}), licence.Applied, false, 6, licence.Valid},
		{"higher revoke after a grant", g1, revoked(2, t0), licence.Applied, true, 2, licence.Missing},
		{"equal revoke after a grant", g1, revoked(1, t0), licence.StaleIgnored, false, 1, licence.Valid},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, out := apply(t, c.cur, c.ev)
			if out != c.want || s.Revoked() != c.revoked || s.Version() != c.wantVersion || licence.Decide(s, t0) != c.wantVerdict {
				t.Fatalf("outcome %s, standing %+v; want %s, revoked %v, v%d, %s", out, s.Snapshot(), c.want, c.revoked, c.wantVersion, c.wantVerdict)
			}
		})
	}
}

// A revoke drops the window: the standing after a revoke is the same whether or not the grant came first.
func TestRevokeDropsTheWindow(t *testing.T) {
	g, _ := apply(t, nil, granted(1, t0, t0.Add(100*hour)))
	r, _ := apply(t, g, revoked(2, t0.Add(hour)))
	tomb, _ := apply(t, nil, revoked(2, t0.Add(hour)))
	if !same(r.Snapshot(), tomb.Snapshot()) {
		t.Fatalf("revoked after a grant %+v differs from a tombstone %+v", r.Snapshot(), tomb.Snapshot())
	}
	if _, has := r.ValidUntil(); has || !r.ValidFrom().IsZero() {
		t.Fatalf("a revoked standing kept its window: %+v", r.Snapshot())
	}
}

func TestAccessors(t *testing.T) {
	until := t0.Add(5 * hour)
	s, _ := apply(t, nil, granted(3, t0, until))
	if s.Associate() != ana || s.Qualification() != reach || !s.ValidFrom().Equal(t0) || s.Version() != 3 || s.Revoked() {
		t.Fatalf("standing = %+v", s.Snapshot())
	}
	if got, ok := s.ValidUntil(); !ok || !got.Equal(until) {
		t.Fatalf("ValidUntil = %v %v", got, ok)
	}
	if _, ok := s.RevokedAt(); ok {
		t.Fatal("a grant has a revoked-at")
	}
	r, _ := apply(t, s, revoked(4, t0.Add(hour)))
	if at, ok := r.RevokedAt(); !ok || !at.Equal(t0.Add(hour)) {
		t.Fatalf("RevokedAt = %v %v", at, ok)
	}
	open, _ := apply(t, nil, granted(1, t0, time.Time{}))
	if _, has := open.ValidUntil(); has {
		t.Fatal("an open-ended grant has an end")
	}
}

func TestApplyRefusesAnInvalidEvent(t *testing.T) {
	bad := map[string]licence.Event{
		"grant, no version":           granted(0, t0, time.Time{}),
		"grant, negative version":     granted(-1, t0, time.Time{}),
		"grant, no start":             granted(1, time.Time{}, time.Time{}),
		"grant, ends at the start":    granted(1, t0, t0),
		"grant, ends before":          granted(1, t0, t0.Add(-hour)),
		"grant, blank associate":      licence.Granted{Qualification: reach, ValidFrom: t0, Version: 1},
		"grant, blank qualification":  licence.Granted{Associate: ana, ValidFrom: t0, Version: 1},
		"revoke, no version":          revoked(0, t0),
		"revoke, no instant":          revoked(1, time.Time{}),
		"revoke, blank associate":     licence.Revoked{Qualification: reach, At: t0, Version: 1},
		"revoke, blank qualification": licence.Revoked{Associate: ana, At: t0, Version: 1},
	}
	cur, _ := apply(t, nil, granted(1, t0, time.Time{}))
	for name, ev := range bad {
		t.Run(name, func(t *testing.T) {
			if _, _, err := licence.Apply(nil, ev); !errors.Is(err, licence.ErrInvalidEvent) {
				t.Fatalf("Apply(nil, %+v) = %v, want ErrInvalidEvent", ev, err)
			}
			if _, _, err := licence.Apply(cur, ev); !errors.Is(err, licence.ErrInvalidEvent) && !errors.Is(err, licence.ErrKeyMismatch) {
				t.Fatalf("Apply(cur, %+v) = %v", ev, err)
			}
		})
	}
}

func TestApplyRefusesAnotherKey(t *testing.T) {
	cur, _ := apply(t, nil, granted(1, t0, time.Time{}))
	for _, ev := range []licence.Event{
		licence.Granted{Associate: "other", Qualification: reach, ValidFrom: t0, Version: 2},
		licence.Granted{Associate: ana, Qualification: "other", ValidFrom: t0, Version: 2},
		licence.Revoked{Associate: "other", Qualification: reach, At: t0, Version: 2},
		licence.Revoked{Associate: ana, Qualification: "other", At: t0, Version: 2},
	} {
		if _, _, err := licence.Apply(cur, ev); !errors.Is(err, licence.ErrKeyMismatch) {
			t.Fatalf("Apply(%+v) = %v, want ErrKeyMismatch", ev, err)
		}
	}
}

func TestTimesAreKeptInUTC(t *testing.T) {
	plus3 := time.FixedZone("x", 3*3600)
	s, _ := apply(t, nil, granted(1, t0.In(plus3), t0.Add(hour).In(plus3)))
	if s.ValidFrom().Location() != time.UTC {
		t.Fatalf("valid_from location = %v", s.ValidFrom().Location())
	}
	if until, _ := s.ValidUntil(); until.Location() != time.UTC {
		t.Fatalf("valid_until location = %v", until.Location())
	}
	r, _ := apply(t, s, revoked(2, t0.In(plus3)))
	if at, _ := r.RevokedAt(); at.Location() != time.UTC {
		t.Fatalf("revoked_at location = %v", at.Location())
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	g, _ := apply(t, nil, granted(1, t0, t0.Add(hour)))
	r, _ := apply(t, nil, revoked(2, t0))
	o, _ := apply(t, nil, granted(1, t0, time.Time{}))
	for _, s := range []*licence.Standing{g, r, o} {
		back, err := licence.Restore(s.Snapshot())
		if err != nil || !same(back.Snapshot(), s.Snapshot()) {
			t.Fatalf("Restore(Snapshot) = %+v, %v; want %+v", back, err, s.Snapshot())
		}
	}
}

func TestRestoreChecksEveryInvariant(t *testing.T) {
	from, until, at := t0, t0.Add(hour), t0
	good := licence.StandingSnapshot{Associate: ana, Qualification: reach, ValidFrom: from, ValidUntil: &until, Version: 1}
	tomb := licence.StandingSnapshot{Associate: ana, Qualification: reach, Revoked: true, RevokedAt: &at, Version: 2}
	if _, err := licence.Restore(good); err != nil {
		t.Fatal(err)
	}
	if _, err := licence.Restore(tomb); err != nil {
		t.Fatal(err)
	}
	zero, early := time.Time{}, t0.Add(-hour)
	for name, mutate := range map[string]func(licence.StandingSnapshot) licence.StandingSnapshot{
		"blank associate":             func(s licence.StandingSnapshot) licence.StandingSnapshot { s.Associate = ""; return s },
		"untrimmed qualification":     func(s licence.StandingSnapshot) licence.StandingSnapshot { s.Qualification = " x"; return s },
		"no version":                  func(s licence.StandingSnapshot) licence.StandingSnapshot { s.Version = 0; return s },
		"grant without a start":       func(s licence.StandingSnapshot) licence.StandingSnapshot { s.ValidFrom = zero; return s },
		"grant ends before it starts": func(s licence.StandingSnapshot) licence.StandingSnapshot { s.ValidUntil = &early; return s },
		"grant ends when it starts":   func(s licence.StandingSnapshot) licence.StandingSnapshot { s.ValidUntil = &from; return s },
		"grant with a zero end":       func(s licence.StandingSnapshot) licence.StandingSnapshot { s.ValidUntil = &zero; return s },
		"grant with a revoked-at":     func(s licence.StandingSnapshot) licence.StandingSnapshot { s.RevokedAt = &at; return s },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := licence.Restore(mutate(good)); !errors.Is(err, licence.ErrInvalidSnapshot) {
				t.Fatalf("err = %v, want ErrInvalidSnapshot", err)
			}
		})
	}
	for name, mutate := range map[string]func(licence.StandingSnapshot) licence.StandingSnapshot{
		"revoked without an instant":  func(s licence.StandingSnapshot) licence.StandingSnapshot { s.RevokedAt = nil; return s },
		"revoked with a zero instant": func(s licence.StandingSnapshot) licence.StandingSnapshot { s.RevokedAt = &zero; return s },
		"revoked with a start":        func(s licence.StandingSnapshot) licence.StandingSnapshot { s.ValidFrom = from; return s },
		"revoked with an end":         func(s licence.StandingSnapshot) licence.StandingSnapshot { s.ValidUntil = &until; return s },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := licence.Restore(mutate(tomb)); !errors.Is(err, licence.ErrInvalidSnapshot) {
				t.Fatalf("err = %v, want ErrInvalidSnapshot", err)
			}
		})
	}
}
