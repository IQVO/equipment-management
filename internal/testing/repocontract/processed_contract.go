package repocontract

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// RunProcessedEventsContract runs the contract of ports.ProcessedEvents.
func RunProcessedEventsContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"processed-first-claim-wins": claimFirst, "processed-ids-are-independent": claimIndependent,
		"processed-claim-rolls-back-with-its-unit-of-work": claimRollback, "processed-claim-commits-with-its-unit-of-work": claimCommit,
		"processed-concurrent-claims-of-one-id": claimRace,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func claim(t *testing.T, e Env, id string) bool {
	t.Helper()
	first, err := e.Processed.Claim(context.Background(), id, created)
	must(t, err)
	return first
}

func claimFirst(t *testing.T, e Env) {
	if !claim(t, e, "evt-1") {
		t.Fatal("the first claim of an id was not first")
	}
	for range 2 {
		if claim(t, e, "evt-1") {
			t.Fatal("a repeated claim was first")
		}
	}
}

func claimIndependent(t *testing.T, e Env) {
	if !claim(t, e, "evt-1") || !claim(t, e, "evt-2") || !claim(t, e, "EVT-1") {
		t.Fatal("a claim of another id was not first (ids are case sensitive)")
	}
}

// A claim made in a unit of work that fails is undone: the redelivered event is applied then, not skipped.
func claimRollback(t *testing.T, e Env) {
	ctx := context.Background()
	boom := errors.New("boom")
	err := e.UoW.Do(ctx, func(ctx context.Context) error {
		if first, err := e.Processed.Claim(ctx, "evt-1", created); err != nil || !first {
			t.Errorf("Claim = %v, %v", first, err)
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Do = %v", err)
	}
	if !claim(t, e, "evt-1") {
		t.Fatal("a rolled-back claim still holds the id")
	}
}

func claimCommit(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error {
		if first, err := e.Processed.Claim(ctx, "evt-1", created); err != nil || !first {
			t.Errorf("Claim = %v, %v", first, err)
		}
		if first, err := e.Processed.Claim(ctx, "evt-1", created); err != nil || first {
			t.Errorf("a second claim in the same unit of work = %v, %v", first, err)
		}
		return nil
	}))
	if claim(t, e, "evt-1") {
		t.Fatal("a committed claim does not hold the id")
	}
}

// Consumers racing for one event id: exactly one is first, and none fails.
func claimRace(t *testing.T, e Env) {
	ctx := context.Background()
	var first atomic.Int32
	errs := race(writers, func(int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error {
			won, err := e.Processed.Claim(ctx, "evt-1", created)
			if won {
				first.Add(1)
			}
			return err
		})
	})
	for _, err := range errs {
		if err != nil {
			t.Fatalf("a claim failed: %v", err)
		}
	}
	if first.Load() != 1 {
		t.Fatalf("%d consumers were first, want exactly 1", first.Load())
	}
}
