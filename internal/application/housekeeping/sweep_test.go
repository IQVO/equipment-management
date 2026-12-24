package housekeeping_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/housekeeping"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// fakeSessions is the use cases the sweeper calls, scripted.
type fakeSessions struct {
	mu       sync.Mutex
	passes   int
	limits   []int
	sweep    views.SweepView
	sweepErr error
	active   int
	countErr error
}

func (f *fakeSessions) SweepSessions(_ context.Context, limit int) (views.SweepView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.passes++
	f.limits = append(f.limits, limit)
	return f.sweep, f.sweepErr
}

func (f *fakeSessions) CountActiveSessions(context.Context) (int, error) { return f.active, f.countErr }

func (f *fakeSessions) passCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.passes
}

// sweepSeen records what the sweeper reports.
type sweepSeen struct {
	mu     sync.Mutex
	ended  []int
	failed []int
	active []int
}

func (s *sweepSeen) SessionsSwept(ended, failed int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended, s.failed = append(s.ended, ended), append(s.failed, failed)
}

func (s *sweepSeen) ActiveSessions(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = append(s.active, n)
}

func TestAPassSweepsAtTheDefaultLimitAndReportsWhatItDid(t *testing.T) {
	svc := &fakeSessions{sweep: views.SweepView{Ended: 3, Failed: 0}, active: 7}
	seen := &sweepSeen{}
	got, err := housekeeping.NewSessionSweeper(svc, seen).Pass(context.Background())
	if err != nil || got.Ended != 3 || got.Failed != 0 {
		t.Fatalf("Pass = %+v, %v", got, err)
	}
	if len(svc.limits) != 1 || svc.limits[0] != 0 {
		t.Fatalf("limits = %v, want the use case's own default (0)", svc.limits)
	}
	if len(seen.ended) != 1 || seen.ended[0] != 3 || seen.failed[0] != 0 || len(seen.active) != 1 || seen.active[0] != 7 {
		t.Fatalf("observer saw ended %v failed %v active %v", seen.ended, seen.failed, seen.active)
	}
}

// A candidate that fails does not hide what ended: the counts are reported and the error comes back.
func TestAFailedCandidateIsCountedAndReturned(t *testing.T) {
	boom := errors.New("session s1: boom")
	svc := &fakeSessions{sweep: views.SweepView{Ended: 2, Failed: 1}, sweepErr: boom, active: 4}
	seen := &sweepSeen{}
	got, err := housekeeping.NewSessionSweeper(svc, seen).Pass(context.Background())
	if !errors.Is(err, boom) || got.Ended != 2 || got.Failed != 1 {
		t.Fatalf("Pass = %+v, %v", got, err)
	}
	if seen.ended[0] != 2 || seen.failed[0] != 1 || seen.active[0] != 4 {
		t.Fatalf("observer saw ended %v failed %v active %v", seen.ended, seen.failed, seen.active)
	}
}

// A count that cannot be read leaves the gauge alone (it keeps its last value) and is not hidden.
func TestACountThatFailsIsReturnedAndNotReported(t *testing.T) {
	boom := errors.New("count failed")
	svc := &fakeSessions{countErr: boom}
	seen := &sweepSeen{}
	if _, err := housekeeping.NewSessionSweeper(svc, seen).Pass(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Pass error = %v, want the count's", err)
	}
	if len(seen.active) != 0 {
		t.Fatalf("a failed count was reported as %v", seen.active)
	}
	if len(seen.ended) != 1 {
		t.Fatalf("the sweep's own counts were not reported: %v", seen.ended)
	}
}

func TestASweeperWithoutAnObserverIsFine(t *testing.T) {
	if _, err := housekeeping.NewSessionSweeper(&fakeSessions{}, nil).Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Run passes at once and then every interval.
func TestRunPassesAtOnceThenEveryInterval(t *testing.T) {
	svc := &fakeSessions{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		housekeeping.NewSessionSweeper(svc, nil).Run(ctx, 5*time.Millisecond)
		close(done)
	}()
	deadline := time.After(5 * time.Second)
	for svc.passCount() < 3 {
		select {
		case <-deadline:
			t.Fatalf("only %d passes", svc.passCount())
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	<-done
}

// blockedSweeps is a use case whose sweep announces itself and waits to be released.
type blockedSweeps struct {
	entered chan struct{}
	release chan struct{}
}

func (b blockedSweeps) SweepSessions(context.Context, int) (views.SweepView, error) {
	b.entered <- struct{}{}
	<-b.release
	return views.SweepView{}, nil
}

func (blockedSweeps) CountActiveSessions(context.Context) (int, error) { return 0, nil }

// Run returns only after the pass in flight has finished, so the pool can be closed right after it.
func TestRunWaitsForThePassInFlight(t *testing.T) {
	svc := blockedSweeps{entered: make(chan struct{}, 8), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		housekeeping.NewSessionSweeper(svc, nil).Run(ctx, time.Hour)
		close(done)
	}()
	<-svc.entered // the first pass is in flight
	cancel()
	select {
	case <-done:
		t.Fatal("Run returned while a pass was in flight")
	case <-time.After(30 * time.Millisecond):
	}
	close(svc.release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the pass finished")
	}
}

// Over the real use cases and the twin: the loop's pass ends what is past its cap and the gauge follows.
func TestAPassOverTheUseCasesEndsAnExpiredSessionAndReportsTheCount(t *testing.T) {
	s, clock := memory.NewStore(), memory.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	svc := usecases.NewService(usecases.Deps{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), UoW: s, Clock: clock, Ids: memory.NewSeqIds(), Events: s,
	})
	ctx := context.Background()
	if _, err := svc.DefineType(ctx, usecases.TypeInput{Code: "tote-cart", Name: "Tote cart", Class: "DEVICE"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"TC-01", "TC-02"} {
		if _, err := svc.RegisterUnit(ctx, "WH1", c, "tote-cart"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.SignOn(ctx, usecases.SignOnInput{Site: "WH1", UnitCode: "TC-01", AssociateID: "A-1"}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(6 * time.Hour)
	if _, err := svc.SignOn(ctx, usecases.SignOnInput{Site: "WH1", UnitCode: "TC-02", AssociateID: "A-2"}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(7 * time.Hour) // the first session is 13 hours old, the second 7: the default cap is 12
	var counted atomic.Int64
	seen := &sweepSeen{}
	got, err := housekeeping.NewSessionSweeper(svc, seen).Pass(ctx)
	counted.Store(int64(len(seen.active)))
	if err != nil || got.Ended != 1 || seen.active[0] != 1 || counted.Load() != 1 {
		t.Fatalf("Pass = %+v, %v; observer active %v", got, err, seen.active)
	}
}
