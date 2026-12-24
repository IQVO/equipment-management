//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
)

// finishSink counts the sends and closes done when the count reaches want.
type finishSink struct {
	want int64
	got  atomic.Int64
	done chan struct{}
	once sync.Once
}

func (s *finishSink) Send(_ context.Context, _ events.Message) error {
	if s.got.Add(1) == s.want {
		s.once.Do(func() { close(s.done) })
	}
	return nil
}

// A burst of events on different keys leaves the outbox in a bounded number of passes: 5001 events sit on 5001 different
// keys (every unit has its own), so a pass claims
// a full batch, a full batch is followed at once by the next pass (the interval is an hour), and 5001 rows take
// ceil(5001 / 100) = 51 passes, counted by the relay itself, not guessed from the time.
func TestFiveThousandEventsOnDistinctKeysLeaveTheOutboxInAFewPasses(t *testing.T) {
	const burst = 5000
	pool := newLeakSafePool(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO outbox_events (event_id, topic, event_type, key, value)
		SELECT 'e-' || g, 'topic', 'x.y.EquipmentAvailabilityChanged', convert_to('unit-' || lpad(g::text, 5, '0'), 'UTF8'), '{}'::bytea
		FROM generate_series(1, $1) g`, burst); err != nil {
		t.Fatal(err)
	}
	insertRow(t, pool, "unit-published", "published")
	sink := &finishSink{want: burst + 1, done: make(chan struct{})}
	observer := &countingObserver{}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_ = newRelay(pool, sink, postgres.WithObserver(observer), postgres.WithInterval(time.Hour)).Run(ctx)
	}()
	var stop sync.Once
	finish := func() { stop.Do(func() { cancel(); <-ended }) }
	t.Cleanup(finish)
	select {
	case <-sink.done:
	case <-time.After(20 * time.Second):
		t.Fatalf("%d of %d events sent after 20 seconds with %d passes: a full batch must be followed at once by another pass", sink.got.Load(), burst+1, observer.passes.Load())
	}
	finish()
	if got, want := observer.passes.Load(), int64((burst+1+99)/100); got > want {
		t.Fatalf("%d relay passes for %d events on distinct keys, want at most %d", got, burst+1, want)
	}
	if n := unpublished(t, pool); n != 0 {
		t.Fatalf("%d rows still unpublished", n)
	}
}
