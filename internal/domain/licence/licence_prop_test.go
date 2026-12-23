package licence_test

import (
	"sort"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// drawEvents draws the events of ONE key: every version is distinct, as the producer's version is monotonic per
// (associate, qualification) across both types, and each event is a grant with a window or a revoke.
func drawEvents(t *rapid.T) []licence.Event {
	n := rapid.IntRange(1, 8).Draw(t, "events")
	versions := rapid.SliceOfNDistinct(rapid.Int64Range(1, 40), n, n, func(v int64) int64 { return v }).Draw(t, "versions")
	events := make([]licence.Event, 0, n)
	for _, v := range versions {
		start := t0.Add(time.Duration(rapid.IntRange(-48, 48).Draw(t, "start")) * hour)
		switch {
		case rapid.Bool().Draw(t, "revoke"):
			events = append(events, licence.Revoked{Associate: ana, Qualification: reach, At: start, Version: shared.Version(v)})
		case rapid.Bool().Draw(t, "open"):
			events = append(events, licence.Granted{Associate: ana, Qualification: reach, ValidFrom: start, Version: shared.Version(v)})
		default:
			end := start.Add(time.Duration(rapid.IntRange(1, 96).Draw(t, "length")) * hour)
			events = append(events, licence.Granted{Associate: ana, Qualification: reach, ValidFrom: start, ValidUntil: end, Version: shared.Version(v)})
		}
	}
	return events
}

func fold(t *rapid.T, events []licence.Event) *licence.Standing {
	var cur *licence.Standing
	for _, ev := range events {
		s, _, err := licence.Apply(cur, ev)
		if err != nil {
			t.Fatalf("Apply(%+v): %v", ev, err)
		}
		cur = &s
	}
	return cur
}

// expected is the reference: the standing is whatever the event with the highest version says.
func expected(events []licence.Event) licence.StandingSnapshot {
	sorted := append([]licence.Event(nil), events...)
	sort.Slice(sorted, func(i, j int) bool { return version(sorted[i]) > version(sorted[j]) })
	switch top := sorted[0].(type) {
	case licence.Granted:
		snap := licence.StandingSnapshot{Associate: ana, Qualification: reach, ValidFrom: top.ValidFrom, Version: int64(top.Version)}
		if !top.ValidUntil.IsZero() {
			until := top.ValidUntil
			snap.ValidUntil = &until
		}
		return snap
	case licence.Revoked:
		at := top.At
		return licence.StandingSnapshot{Associate: ana, Qualification: reach, Revoked: true, RevokedAt: &at, Version: int64(top.Version)}
	}
	panic("unreachable")
}

func version(ev licence.Event) shared.Version {
	switch e := ev.(type) {
	case licence.Granted:
		return e.Version
	case licence.Revoked:
		return e.Version
	}
	return 0
}

func same(a, b licence.StandingSnapshot) bool {
	ptr := func(x, y *time.Time) bool { return (x == nil && y == nil) || (x != nil && y != nil && x.Equal(*y)) }
	return a.Associate == b.Associate && a.Qualification == b.Qualification && a.ValidFrom.Equal(b.ValidFrom) && ptr(a.ValidUntil, b.ValidUntil) &&
		a.Revoked == b.Revoked && ptr(a.RevokedAt, b.RevokedAt) && a.Version == b.Version
}

// Any permutation of one event set, with any event delivered twice, converges on the standing of the highest
// version.
func TestPropAnyOrderOfGrantsAndRevokesConverges(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		events := drawEvents(t)
		want := expected(events)
		order := rapid.Permutation(events).Draw(t, "order")
		if got := fold(t, order).Snapshot(); !same(got, want) {
			t.Fatalf("in order %v: standing %+v, want %+v", versions(order), got, want)
		}
		// Redelivery: every event again, in another order, changes nothing.
		again := append(append([]licence.Event(nil), order...), rapid.Permutation(events).Draw(t, "redelivery")...)
		if got := fold(t, again).Snapshot(); !same(got, want) {
			t.Fatalf("with redelivery %v: standing %+v, want %+v", versions(again), got, want)
		}
	})
}

func versions(events []licence.Event) []shared.Version {
	out := make([]shared.Version, len(events))
	for i, e := range events {
		out[i] = version(e)
	}
	return out
}

// wantOutcome is the reference for Apply's outcome.
func wantOutcome(cur *licence.Standing, ev licence.Event) licence.Outcome {
	_, isRevoke := ev.(licence.Revoked)
	switch {
	case cur == nil && isRevoke:
		return licence.Tombstoned
	case cur == nil || version(ev) > cur.Version():
		return licence.Applied
	}
	return licence.StaleIgnored
}

// Outcomes follow the rule: an event of a higher version than the standing is applied (a revoke of an unseen key is
// a tombstone), any other is ignored and leaves the standing as it was.
func TestPropOutcomeFollowsTheVersion(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		var cur *licence.Standing
		for _, ev := range rapid.Permutation(drawEvents(t)).Draw(t, "order") {
			next, out, err := licence.Apply(cur, ev)
			if err != nil {
				t.Fatal(err)
			}
			if want := wantOutcome(cur, ev); out != want {
				t.Fatalf("event %+v over %v: outcome %s, want %s", ev, cur, out, want)
			}
			if out == licence.StaleIgnored && !same(next.Snapshot(), cur.Snapshot()) {
				t.Fatalf("event %+v over v%d: ignored but the standing changed", ev, cur.Version())
			}
			cur = &next
		}
	})
}

// Decide is checked against the plain rule of the design on any standing and instant.
func TestPropDecideAgainstTheRule(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		cur := fold(t, drawEvents(t))
		now := t0.Add(time.Duration(rapid.IntRange(-100, 150).Draw(t, "now")) * hour)
		snap := cur.Snapshot()
		var want licence.Verdict
		switch {
		case snap.Revoked:
			want = licence.Missing
		case snap.ValidFrom.After(now):
			want = licence.NotYetValid
		case snap.ValidUntil != nil && !snap.ValidUntil.After(now):
			want = licence.Expired
		default:
			want = licence.Valid
		}
		if got := licence.Decide(cur, now); got != want {
			t.Fatalf("Decide(%+v, %v) = %s, want %s", snap, now, got, want)
		}
	})
}

// TestPropLicenceGeneratorsReachEveryVerdict asserts the draws above are not stuck on one answer.
func TestPropLicenceGeneratorsReachEveryVerdict(t *testing.T) {
	seen := map[licence.Verdict]int{}
	outcomes := map[licence.Outcome]int{}
	rapid.Check(t, func(t *rapid.T) {
		events := rapid.Permutation(drawEvents(t)).Draw(t, "order")
		var cur *licence.Standing
		for _, ev := range events {
			next, out, err := licence.Apply(cur, ev)
			if err != nil {
				t.Fatal(err)
			}
			outcomes[out]++
			cur = &next
		}
		seen[licence.Decide(cur, t0.Add(time.Duration(rapid.IntRange(-100, 150).Draw(t, "now"))*hour))]++
	})
	for _, v := range []licence.Verdict{licence.Valid, licence.Missing, licence.Expired, licence.NotYetValid} {
		if seen[v] == 0 {
			t.Errorf("the generators never produced %s", v)
		}
	}
	for _, o := range []licence.Outcome{licence.Applied, licence.StaleIgnored, licence.Tombstoned} {
		if outcomes[o] == 0 {
			t.Errorf("the generators never produced %s", o)
		}
	}
}
