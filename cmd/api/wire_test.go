package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/housekeeping"
	"github.com/claudioed/equipment-management/internal/application/views"
)

func TestTheHTTPServerHasItsLimits(t *testing.T) {
	s := newHTTPServer(nil)
	if s.ReadHeaderTimeout != 5*time.Second || s.ReadTimeout != 30*time.Second || s.IdleTimeout != 120*time.Second || s.MaxHeaderBytes != 64<<10 {
		t.Fatalf("limits = %v %v %v %d", s.ReadHeaderTimeout, s.ReadTimeout, s.IdleTimeout, s.MaxHeaderBytes)
	}
}

// A loop outlives the context that starts the shutdown; only its stop func ends it, after the pass in flight.
func TestStartLoopOutlivesTheShutdownContextAndStopWaitsForThePass(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	finished := false
	started := make(chan struct{})
	stop := startLoop(ctx, func(loop context.Context) {
		close(started)
		<-loop.Done()
		time.Sleep(50 * time.Millisecond) // the pass in flight
		mu.Lock()
		finished = true
		mu.Unlock()
	})
	<-started
	cancel()
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if finished {
		t.Fatal("the loop ended with the shutdown context")
	}
	mu.Unlock()
	stop()
	mu.Lock()
	defer mu.Unlock()
	if !finished {
		t.Fatal("stop returned before the pass in flight finished")
	}
}

// The pool closes after every loop that uses it has stopped, in the order given.
func TestBackgroundStopsRunInOrderBeforeThePoolCloses(t *testing.T) {
	var order []string
	stopBackgroundThenClosePool([]func(){func() { order = append(order, "purger") }}, func() { order = append(order, "pool") })
	if len(order) != 2 || order[0] != "purger" || order[1] != "pool" {
		t.Fatalf("order = %v", order)
	}
}

// Events are published by a later change; until then a command's events are dropped, and the sink says so by name.
func TestTheUnpublishedSinkAcceptsEveryEvent(t *testing.T) {
	if err := (unpublishedEvents{}).Append(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// sweepCounter is the use cases the sweeper calls, counting its passes.
type sweepCounter struct{ passes atomic.Int64 }

func (c *sweepCounter) SweepSessions(context.Context, int) (views.SweepView, error) {
	c.passes.Add(1)
	return views.SweepView{}, nil
}

func (*sweepCounter) CountActiveSessions(context.Context) (int, error) { return 0, nil }

// The sweep loop passes at once, goes on every interval after the shutdown context ended, and stops when its stop func
// is called, not before.
func TestStartSweeperPassesAtOnceAndOutlivesTheShutdownContext(t *testing.T) {
	svc := &sweepCounter{}
	ctx, cancel := context.WithCancel(context.Background())
	stop := startSweeper(ctx, housekeeping.NewSessionSweeper(svc, nil), 5*time.Millisecond)
	deadline := time.After(5 * time.Second)
	for svc.passes.Load() < 1 {
		select {
		case <-deadline:
			t.Fatal("no pass at once")
		case <-time.After(time.Millisecond):
		}
	}
	cancel() // the shutdown context: the loop goes on until it is stopped
	before := svc.passes.Load()
	for svc.passes.Load() < before+2 {
		select {
		case <-deadline:
			t.Fatal("the loop stopped with the shutdown context")
		case <-time.After(time.Millisecond):
		}
	}
	stop()
	after := svc.passes.Load()
	time.Sleep(30 * time.Millisecond)
	if svc.passes.Load() != after {
		t.Fatal("the loop passed again after its stop returned")
	}
}
