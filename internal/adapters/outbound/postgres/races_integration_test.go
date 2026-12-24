//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// fleet is a world of plain carts at WH1, with no licence and no gate: a sign-on is decided by the units and the
// associates alone.
func fleet(t *testing.T, carts int) *world {
	t.Helper()
	w := newWorld(t)
	ctx := context.Background()
	_, err := w.svc.DefineType(ctx, usecases.TypeInput{Code: "cart", Name: "Picking cart", Class: "MOBILE_AID"})
	w.must(err)
	for i := 1; i <= carts; i++ {
		_, err = w.svc.RegisterUnit(ctx, siteWH1, fmt.Sprintf("C-%02d", i), "cart")
		w.must(err)
	}
	return w
}

// fanOut runs fn on n goroutines released together and returns what each returned.
func fanOut(n int, fn func(i int) error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn(i)
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// tally counts the answers by outcome.
func tally(errs []error) map[string]int {
	out := map[string]int{}
	for _, err := range errs {
		out[outcome(err)]++
	}
	return out
}

// One associate signing on to several units at once ends on exactly one of them, whatever the unit: the partial
// unique index on the associate is the arbiter, and the losers are told "already signed on", never a database error.
func TestOneAssociateSigningOnToManyUnitsAtOnceWinsOnExactlyOne(t *testing.T) {
	const units = 8
	w := fleet(t, units)
	for round := range 10 {
		errs := fanOut(units, func(i int) error {
			return discard(w.svc.SignOn(context.Background(), usecases.SignOnInput{Site: siteWH1, UnitCode: fmt.Sprintf("C-%02d", i+1), AssociateID: "A-1"}))
		})
		if got := tally(errs); got["ok"] != 1 || got["associate-already-signed-on"] != units-1 {
			t.Fatalf("round %d: answers = %v, want one ok and %d associate-already-signed-on", round, got, units-1)
		}
		active, err := w.svc.ListSessions(context.Background(), usecases.ListSessionsQuery{Site: siteWH1, Status: "ACTIVE"})
		w.must(err)
		if len(active.Items) != 1 {
			t.Fatalf("round %d: %d active sessions, want 1", round, len(active.Items))
		}
		if bad := w.invariants(); len(bad) > 0 {
			t.Fatalf("round %d: %v", round, bad)
		}
		_, err = w.svc.SignOff(context.Background(), active.Items[0].ID, "")
		w.must(err)
	}
}

// Several associates signing on to one unit at once: exactly one holds it, the rest are told it is in use.
func TestManyAssociatesSigningOnToOneUnitAtOnceWinExactlyOne(t *testing.T) {
	const associates = 8
	w := fleet(t, 1)
	for round := range 10 {
		errs := fanOut(associates, func(i int) error {
			return discard(w.svc.SignOn(context.Background(), usecases.SignOnInput{Site: siteWH1, UnitCode: "C-01", AssociateID: fmt.Sprintf("A-%d", i+1)}))
		})
		if got := tally(errs); got["ok"] != 1 || got["unit-in-use"] != associates-1 {
			t.Fatalf("round %d: answers = %v, want one ok and %d unit-in-use", round, got, associates-1)
		}
		if bad := w.invariants(); len(bad) > 0 {
			t.Fatalf("round %d: %v", round, bad)
		}
		active, err := w.svc.GetActiveSessionForUnit(context.Background(), siteWH1, "C-01")
		w.must(err)
		_, err = w.svc.SignOff(context.Background(), active.ID, "")
		w.must(err)
	}
}

// The same associate on the same unit many times at once is one session: the others get it back.
func TestTheSameAssociateSigningOnToTheSameUnitManyTimesAtOnceIsOneSession(t *testing.T) {
	w := fleet(t, 1)
	errs := fanOut(8, func(int) error {
		return discard(w.svc.SignOn(context.Background(), usecases.SignOnInput{Site: siteWH1, UnitCode: "C-01", AssociateID: "A-1"}))
	})
	if got := tally(errs); got["ok"] != 8 {
		t.Fatalf("answers = %v, want every sign-on answered with the session", got)
	}
	all, err := w.svc.ListSessions(context.Background(), usecases.ListSessionsQuery{Site: siteWH1})
	w.must(err)
	if len(all.Items) != 1 {
		t.Fatalf("%d sessions, want 1", len(all.Items))
	}
}

// gate pauses the call it is wrapped in once, after the call has taken its lock, until release is closed.
type gate struct {
	armed   atomic.Bool
	once    sync.Once
	reached chan struct{}
	release chan struct{}
}

func newGate() *gate { return &gate{reached: make(chan struct{}), release: make(chan struct{})} }

// hold is called right after the lock was taken: once armed, the first caller signals and waits. The seed of the world
// runs the same calls and must not be held.
func (g *gate) hold() {
	if !g.armed.Load() {
		return
	}
	g.once.Do(func() {
		close(g.reached)
		<-g.release
	})
}

func (g *gate) waitReached(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(30 * time.Second):
		t.Fatal("the command never reached the lock it was to hold")
	}
}

// holdingLicences pauses the first share lock of a licence row, as a sign-on takes it.
type holdingLicences struct {
	ports.LicenceRepo
	g *gate
}

func (h holdingLicences) GetForShare(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	st, err := h.LicenceRepo.GetForShare(ctx, a, q)
	h.g.hold()
	return st, err
}

// waitForLockWait returns once some session of the database waits for a row lock, and fails when none does: the
// proof that a command is blocked behind a lock rather than merely slow.
func waitForLockWait(t *testing.T, w *world) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		w.must(w.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n))
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no command waits for a row lock: the second command did not block behind the first")
}

// A revoke that arrives while a sign-on holds its licence row: without the share lock the revoke would commit
// between the sign-on's read of the licence and its commit, scan the sessions, find none and leave a revoked
// associate signed on. With it the revoke waits for the sign-on, then sees the session and ends it.
func TestARevokeRacingASignOnWaitsForItAndThenEndsTheSession(t *testing.T) {
	g := newGate()
	w := newWorldWith(t, func(d *deps) { d.Licences = holdingLicences{d.Licences, g} })
	w.seed()
	g.armed.Store(true)
	ctx := context.Background()
	signOn := make(chan error, 1)
	go func() {
		signOn <- discard(w.svc.SignOn(ctx, usecases.SignOnInput{Site: siteWH1, UnitCode: "RT-01", AssociateID: "A-1"}))
	}()
	g.waitReached(t) // the sign-on has read the licence and holds it for share
	revoke := make(chan error, 1)
	go func() {
		revoke <- discard(w.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "A-1", Qualification: "reach-truck", At: t0, Version: 2}))
	}()
	waitForLockWait(t, w) // the revoke waits for the share lock
	select {
	case err := <-revoke:
		t.Fatalf("the revoke finished (%v) while the sign-on still held the licence row", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(g.release)
	if err := <-signOn; err != nil {
		t.Fatalf("sign-on: %v", err)
	}
	if err := <-revoke; err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if bad := w.invariants(); len(bad) > 0 {
		t.Fatalf("%v", bad)
	}
	got, err := w.svc.ListSessions(ctx, usecases.ListSessionsQuery{Site: siteWH1, AssociateID: "A-1"})
	w.must(err)
	if len(got.Items) != 1 || got.Items[0].Status != "ENDED" || got.Items[0].EndedReason != "LICENCE_REVOKED" {
		t.Fatalf("A-1's sessions = %+v, want one, ended LICENCE_REVOKED", got.Items)
	}
	if u, err := w.svc.GetUnit(ctx, siteWH1, "RT-01"); err != nil || u.Status != "AVAILABLE" {
		t.Fatalf("RT-01 = %+v, %v; want AVAILABLE", u, err)
	}
}

// holdingUnits pauses the first update lock of a unit row, however the unit is found.
type holdingUnits struct {
	ports.UnitRepo
	g *gate
}

func holdUpdate(r ports.UnitRepo, g *gate) ports.UnitRepo { return holdingUnits{r, g} }

func (h holdingUnits) GetForUpdate(ctx context.Context, id shared.UnitID) (*equipment.Unit, error) {
	u, err := h.UnitRepo.GetForUpdate(ctx, id)
	h.g.hold()
	return u, err
}

func (h holdingUnits) GetByKeyForUpdate(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (*equipment.Unit, error) {
	u, err := h.UnitRepo.GetByKeyForUpdate(ctx, site, code)
	h.g.hold()
	return u, err
}

// A defect report that arrives while a sign-off holds the unit: the defect waits for the unit lock, and by the time
// it has it the unit is no longer in use, so it is refused and nothing is half done.
func TestADefectRacingASignOffWaitsForItAndIsRefused(t *testing.T) {
	g := newGate()
	w := newWorldWith(t, func(d *deps) { d.Units = holdUpdate(d.Units, g) })
	w.seed()
	g.armed.Store(true)
	ctx := context.Background()
	signOff := make(chan error, 1)
	go func() { signOff <- discard(w.svc.SignOff(ctx, memory.SeqSessionID(1).String(), "OPERATOR")) }()
	g.waitReached(t)
	defect := make(chan error, 1)
	go func() { defect <- discard(w.svc.ReportDefect(ctx, siteWH1, "RT-02")) }()
	waitForLockWait(t, w)
	select {
	case err := <-defect:
		t.Fatalf("the defect report finished (%v) while the sign-off still held the unit", err)
	case <-time.After(300 * time.Millisecond):
	}
	close(g.release)
	if err := <-signOff; err != nil {
		t.Fatalf("sign-off: %v", err)
	}
	if got := outcome(<-defect); got != "illegal-transition" {
		t.Fatalf("the defect report = %s, want illegal-transition (the unit was signed off first)", got)
	}
	if bad := w.invariants(); len(bad) > 0 {
		t.Fatalf("%v", bad)
	}
	if u, err := w.svc.GetUnit(ctx, siteWH1, "RT-02"); err != nil || u.Status != "AVAILABLE" {
		t.Fatalf("RT-02 = %+v, %v; want AVAILABLE", u, err)
	}
	s, err := w.svc.GetSession(ctx, memory.SeqSessionID(1).String())
	if err != nil || s.Status != "ENDED" || s.EndedReason != "OPERATOR" {
		t.Fatalf("the session = %+v, %v; want ended by the operator", s, err)
	}
}
