package main

import (
	"context"
	"sync"
	"testing"
	"time"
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
