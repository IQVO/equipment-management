package housekeeping_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/housekeeping"
	"github.com/claudioed/equipment-management/internal/application/repository"
)

// The two purges are ONE loop on the one interval: each tick runs the idempotency purge and then the outbox purge, the
// first tick at once, and an error of the first never skips the second.
func TestTheJoinedLoopRunsBothPurgesAtOnceAndEveryInterval(t *testing.T) {
	idemStore := &blockingIdempotency{}
	outStore := &fakeOutbox{}
	idem := housekeeping.NewIdempotencyPurger(idemStore, memory.NewFixedClock(now), nil)
	out := housekeeping.NewOutboxPurger(outStore, memory.NewFixedClock(now), time.Hour, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { housekeeping.RunPurges(ctx, 5*time.Millisecond, idem, out); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for (idemStore.calls.Load() < 3 || outStore.calls.Load() < 3) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if idemStore.calls.Load() < 3 || outStore.calls.Load() < 3 {
		t.Fatalf("idempotency passes %d, outbox passes %d: want at least three of each (at once, then every interval)", idemStore.calls.Load(), outStore.calls.Load())
	}
	if d := idemStore.calls.Load() - outStore.calls.Load(); d < -1 || d > 1 {
		t.Fatalf("the two purges ran %d and %d times: one loop runs them together", idemStore.calls.Load(), outStore.calls.Load())
	}
}

// blockingIdempotency is an idempotency store whose purge fails: the outbox purge must still run.
type blockingIdempotency struct{ calls atomic.Int32 }

func (b *blockingIdempotency) Purge(context.Context, time.Time, int) (int, error) {
	b.calls.Add(1)
	return 0, errors.New("the database says no")
}

func (b *blockingIdempotency) Lookup(context.Context, string, time.Time) (repository.IdempotencyRecord, bool, error) {
	return repository.IdempotencyRecord{}, false, nil
}

func (b *blockingIdempotency) Save(context.Context, repository.IdempotencyRecord) error { return nil }

// The loop returns only after the pass in flight has finished, so the pool can close right after it.
func TestTheJoinedLoopReturnsAfterThePassInFlight(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	out := housekeeping.NewOutboxPurger(&gatedOutbox{started: started, release: release}, memory.NewFixedClock(now), time.Hour, nil)
	idem := housekeeping.NewIdempotencyPurger(&blockingIdempotency{}, memory.NewFixedClock(now), nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { housekeeping.RunPurges(ctx, time.Hour, idem, out); close(done) }()
	<-started
	cancel()
	select {
	case <-done:
		t.Fatal("the loop returned while the outbox pass was still running")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not return after the pass finished")
	}
}

type gatedOutbox struct{ started, release chan struct{} }

func (g *gatedOutbox) PurgePublished(context.Context, time.Time, int) (int, error) {
	close(g.started)
	<-g.release
	return 0, nil
}
