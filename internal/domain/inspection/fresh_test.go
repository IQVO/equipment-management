package inspection_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

func TestValidityConstants(t *testing.T) {
	if inspection.MinValidityHours != 1 || inspection.MaxValidityHours != 24 || inspection.DefaultValidityHours != 8 {
		t.Fatalf("validity hours are %d..%d default %d, want 1..24 default 8", inspection.MinValidityHours, inspection.MaxValidityHours, inspection.DefaultValidityHours)
	}
	for h, want := range map[int]bool{-1: false, 0: false, 1: true, 8: true, 24: true, 25: false} {
		if inspection.ValidValidityHours(h) != want {
			t.Errorf("ValidValidityHours(%d) = %v, want %v", h, !want, want)
		}
	}
}

func TestFreshBoundary(t *testing.T) {
	pass := t0
	for _, hours := range []int{1, 8, 24} {
		limit := pass.Add(time.Duration(hours) * time.Hour)
		cases := []struct {
			name string
			now  time.Time
			want bool
		}{
			{"at the pass", pass, true},
			{"one nanosecond before the limit", limit.Add(-time.Nanosecond), true},
			{"exactly at the limit", limit, false},
			{"one nanosecond after the limit", limit.Add(time.Nanosecond), false},
			{"far after the limit", limit.Add(100 * time.Hour), false},
		}
		for _, c := range cases {
			if got := inspection.Fresh(&pass, c.now, hours); got != c.want {
				t.Errorf("hours %d, %s: Fresh = %v, want %v", hours, c.name, got, c.want)
			}
		}
	}
}

func TestFreshWithNoPassIsFalse(t *testing.T) {
	if inspection.Fresh(nil, t0, inspection.DefaultValidityHours) {
		t.Fatal("a unit that never passed is not fresh")
	}
}

func TestFreshFailsClosedOnAnInvalidWindow(t *testing.T) {
	pass := t0
	for _, hours := range []int{-5, 0, 25, 1000} {
		if inspection.Fresh(&pass, pass, hours) {
			t.Errorf("Fresh with %d hours = true: an invalid window must refuse", hours)
		}
	}
}

func TestFreshIsEvaluatedFromTheInstantNotTheZone(t *testing.T) {
	pass := t0
	zone := time.FixedZone("x", 5*3600)
	limit := pass.Add(8 * time.Hour)
	if !inspection.Fresh(&pass, limit.Add(-time.Second).In(zone), 8) || inspection.Fresh(&pass, limit.In(zone), 8) {
		t.Fatal("freshness depends on the zone of now")
	}
}

func TestFreshDoesNotUseTheClockOfTheMachine(t *testing.T) {
	// A pass far in the past is stale and one far in the future is fresh, whatever time the test runs at.
	past := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	future := time.Date(2999, 1, 1, 0, 0, 0, 0, time.UTC)
	if inspection.Fresh(&past, past.Add(25*time.Hour), 24) || !inspection.Fresh(&future, future.Add(time.Minute), 1) {
		t.Fatal("Fresh depends on something other than its arguments")
	}
}

func TestValidUntil(t *testing.T) {
	pass := t0
	got, ok := inspection.ValidUntil(&pass, 8)
	if !ok || !got.Equal(t0.Add(8*time.Hour)) {
		t.Fatalf("ValidUntil = %v, %v", got, ok)
	}
	if got, ok := inspection.ValidUntil(nil, 8); ok || !got.IsZero() {
		t.Fatalf("ValidUntil(nil) = %v, %v; want absent", got, ok)
	}
	if got, ok := inspection.ValidUntil(&pass, 0); ok || !got.IsZero() {
		t.Fatalf("ValidUntil with 0 hours = %v, %v; want absent", got, ok)
	}
}

// The property tests compare Fresh with a reference written in integer nanoseconds, not with time.Time arithmetic.

func TestPropFreshAgainstIntegerArithmetic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pass := t0.Add(time.Duration(rapid.Int64Range(-1_000_000, 1_000_000).Draw(t, "passOffsetSeconds")) * time.Second)
		hours := rapid.IntRange(-2, 30).Draw(t, "hours")
		deltaNs := rapid.Int64Range(-100_000*int64(time.Second), 100_000*int64(time.Second)).Draw(t, "deltaNs")
		if rapid.Bool().Draw(t, "nearTheLimit") && hours >= 1 {
			deltaNs = int64(hours)*3600*1_000_000_000 + rapid.Int64Range(-2, 2).Draw(t, "jitter")
		}
		now := pass.Add(time.Duration(deltaNs))
		want := hours >= 1 && hours <= 24 && deltaNs < int64(hours)*3600*1_000_000_000
		if got := inspection.Fresh(&pass, now, hours); got != want {
			t.Fatalf("Fresh(pass, pass+%dns, %dh) = %v, want %v", deltaNs, hours, got, want)
		}
	})
}

func TestPropFreshIsMonotoneInNowAndInHours(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pass := t0
		a := time.Duration(rapid.Int64Range(0, 30*3600).Draw(t, "a")) * time.Second
		b := a + time.Duration(rapid.Int64Range(0, 3600).Draw(t, "b"))*time.Second
		hours := rapid.IntRange(1, 24).Draw(t, "hours")
		if inspection.Fresh(&pass, pass.Add(b), hours) && !inspection.Fresh(&pass, pass.Add(a), hours) {
			t.Fatalf("fresh at +%v but not at the earlier +%v (%dh)", b, a, hours)
		}
		if h2 := hours + rapid.IntRange(0, 24-hours).Draw(t, "extra"); inspection.Fresh(&pass, pass.Add(a), hours) && !inspection.Fresh(&pass, pass.Add(a), h2) {
			t.Fatalf("fresh with %dh but not with the longer %dh", hours, h2)
		}
	})
}

func TestPropFreshAgreesWithValidUntil(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pass := t0.Add(time.Duration(rapid.Int64Range(-100_000, 100_000).Draw(t, "p")) * time.Second)
		hours := rapid.IntRange(1, 24).Draw(t, "hours")
		now := pass.Add(time.Duration(rapid.Int64Range(-1000, 90_000).Draw(t, "n")) * time.Second)
		until, ok := inspection.ValidUntil(&pass, hours)
		if !ok || inspection.Fresh(&pass, now, hours) != now.Before(until) {
			t.Fatalf("Fresh disagrees with ValidUntil %v at %v", until, now)
		}
	})
}
