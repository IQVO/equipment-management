package postgres

import (
	"context"
	"errors"
	"testing"
)

type lockStep struct {
	rank lockRank
	key  string
	want bool // refused
}

// run takes the locks of the steps in a context with the record of a unit of work and checks each answer.
func runSteps(t *testing.T, ctx context.Context, steps []lockStep) {
	t.Helper()
	for i, s := range steps {
		err := beforeLock(ctx, s.rank)
		if err == nil {
			err = afterLock(ctx, s.rank, s.key)
		}
		if got := errors.Is(err, ErrLockOrder); got != s.want || (!s.want && err != nil) {
			t.Fatalf("step %d (%s %q): error = %v, want refused = %v", i, rankNames[s.rank], s.key, err, s.want)
		}
	}
}

// The record of a unit of work: ranks never go down, keys of one rank never go down, and the same row may be taken
// again.
func TestTheLockLogFollowsTheOrderOfTheDesign(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps []lockStep
	}{
		{"licence, unit, session", []lockStep{{rankLicence, "A-1/q", false}, {rankUnit, "u1", false}, {rankSession, "s1", false}}},
		{"a type first", []lockStep{{rankType, "cart", false}, {rankUnit, "u1", false}}},
		{"two units in ascending order", []lockStep{{rankUnit, "u1", false}, {rankUnit, "u2", false}}},
		{"the same unit twice", []lockStep{{rankUnit, "u1", false}, {rankUnit, "u1", false}}},
		{"a unit after a session", []lockStep{{rankSession, "s1", false}, {rankUnit, "u1", true}}},
		{"a licence after a unit", []lockStep{{rankUnit, "u1", false}, {rankLicence, "A-1/q", true}}},
		{"a type after a licence", []lockStep{{rankLicence, "A-1/q", false}, {rankType, "cart", true}}},
		{"two units in descending order", []lockStep{{rankUnit, "u2", false}, {rankUnit, "u1", true}}},
		{"a refused read leaves the record as it was", []lockStep{{rankUnit, "u2", false}, {rankUnit, "u1", true}, {rankSession, "s1", false}}},
		{"keys restart at a higher rank", []lockStep{{rankUnit, "u9", false}, {rankSession, "s1", false}}},
	} {
		t.Run(c.name, func(t *testing.T) { runSteps(t, withLockLog(context.Background()), c.steps) })
	}
}

// With no record (outside a unit of work) nothing is refused: a statement that locks on its own holds the row only
// until it ends.
func TestNoRecordMeansNoRefusal(t *testing.T) {
	runSteps(t, context.Background(), []lockStep{{rankSession, "s1", false}, {rankLicence, "A-1/q", false}, {rankUnit, "u2", false}, {rankUnit, "u1", false}})
}
