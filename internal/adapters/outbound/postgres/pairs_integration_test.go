//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// command is one use case call a pair runs: its name and what it does against the seeded world.
type command struct {
	name string
	run  func(ctx context.Context, svc *usecases.Service) error
}

func discard[T any](_ T, err error) error { return err }

// commands is every command that takes a row lock or races for a key, aimed so that most of them meet another one
// on the same unit, associate, licence or key. The seed has A-3 signed on to RT-02, CT-02 out of service, the other
// units available and every associate licensed.
func commands() []command {
	signOn := func(unit, who string) func(context.Context, *usecases.Service) error {
		return func(ctx context.Context, s *usecases.Service) error {
			return discard(s.SignOn(ctx, usecases.SignOnInput{Site: siteWH1, UnitCode: unit, AssociateID: who}))
		}
	}
	revoke := func(who string, version int64) func(context.Context, *usecases.Service) error {
		return func(ctx context.Context, s *usecases.Service) error {
			return discard(s.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: who, Qualification: "reach-truck", At: t0, Version: version}))
		}
	}
	return []command{
		{"signOn A-1 on RT-01", signOn("RT-01", "A-1")},
		{"signOn A-1 on CT-01", signOn("CT-01", "A-1")},
		{"signOn A-2 on RT-01", signOn("RT-01", "A-2")},
		{"signOn A-3 on RT-02 again", signOn("RT-02", "A-3")},
		{"signOn A-1 on RT-02", signOn("RT-02", "A-1")},
		{"signOn A-3 on RT-03", signOn("RT-03", "A-3")},
		{"signOff A-3's session", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.SignOff(ctx, memory.SeqSessionID(1).String(), "OPERATOR"))
		}},
		{"supervisor ends A-3's session", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.EndSession(ctx, memory.SeqSessionID(1).String(), "SESSION_EXPIRED"))
		}},
		{"take RT-02 (in use) out of service", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.TakeUnitOutOfService(ctx, siteWH1, "RT-02", "REPAIR"))
		}},
		{"take RT-01 out of service", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.TakeUnitOutOfService(ctx, siteWH1, "RT-01", "DAMAGE"))
		}},
		{"report a defect on RT-02", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.ReportDefect(ctx, siteWH1, "RT-02"))
		}},
		{"revoke A-3's licence", revoke("A-3", 2)},
		{"revoke A-1's licence", revoke("A-1", 2)},
		{"grant A-3 a licence that ran out", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: "A-3", Qualification: "reach-truck", ValidFrom: t0.Add(-2 * time.Hour), ValidUntil: t0.Add(-time.Hour), Version: 2}))
		}},
		{"sweep", func(ctx context.Context, s *usecases.Service) error { return discard(s.SweepSessions(ctx, 0)) }},
		{"return CT-02 to service", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.ReturnUnitToService(ctx, siteWH1, "CT-02"))
		}},
		{"start charging CT-03", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.StartCharging(ctx, siteWH1, "CT-03"))
		}},
		{"sign on A-2 to CT-03", signOn("CT-03", "A-2")},
		{"inspect RT-01", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.SubmitInspection(ctx, usecases.SubmitInspectionInput{Site: siteWH1, UnitCode: "RT-01", AssociateID: "A-2", TemplateVersion: 1, Answers: map[string]string{"horn": "OK", "brakes": "DEFECT"}}))
		}},
		{"register RT-04", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.RegisterUnit(ctx, siteWH1, "RT-04", "reach-truck"))
		}},
		{"define a type", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.DefineType(ctx, usecases.TypeInput{Code: "pallet-jack", Name: "Pallet jack", Class: "MOBILE_AID"}))
		}},
		{"redefine the cart type", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.RedefineType(ctx, usecases.TypeInput{Code: "cart", Name: "Picking cart 2", Class: "MOBILE_AID"}, 1))
		}},
		{"stop checking licences", func(ctx context.Context, s *usecases.Service) error {
			return discard(s.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: siteWH1, InspectionValidityHours: 8, SessionMaxHours: 12, ExpectedVersion: 1}))
		}},
	}
}

// run executes c the way a client would: a refusal that says "somebody else changed it, try again" is retried, up to
// three times, and the answer is the last one. retries counts the retries.
func run(c command, svc *usecases.Service, retries *int, mu *sync.Mutex) string {
	for attempt := 0; ; attempt++ {
		got := outcome(c.run(context.Background(), svc))
		if got != "concurrent-update" || attempt == 3 {
			return got
		}
		mu.Lock()
		*retries++
		mu.Unlock()
	}
}

// result is what a pair of commands left behind: what each answered and the state.
type result struct{ a, b, state string }

func (r result) String() string { return fmt.Sprintf("first=%s second=%s\n%s", r.a, r.b, r.state) }

func rounds() int {
	if v, err := strconv.Atoi(os.Getenv("PAIR_ROUNDS")); err == nil && v > 0 {
		return v
	}
	return 6
}

// Every pair of commands, the command with itself included, runs at the same moment on real transactions, round
// after round. Two things must hold each time: no command ends in anything the catalogue of refusals does not name
// (a deadlock, a lock wait that timed out and a refusal of the lock-order guard all surface as "UNEXPECTED"), and the
// state and the answers equal those of one of the two serial orders, so the commands behaved as if one ran before
// the other. The invariants of the world hold after every round.
func TestEveryPairOfCommandsRunsConcurrentlyWithoutDeadlockAndAsIfInSomeOrder(t *testing.T) {
	w := newWorld(t)
	w.seed()
	w.saveSeed()
	cmds := commands()
	var mu sync.Mutex
	retries, runs := 0, 0
	serial := func(first, second command) result {
		w.reset()
		a := run(first, w.svc, &retries, &mu)
		b := run(second, w.svc, &retries, &mu)
		return result{a: a, b: b, state: w.fingerprint()}
	}
	for i, x := range cmds {
		for _, y := range cmds[i:] {
			t.Run(x.name+" with "+y.name, func(t *testing.T) {
				xy := serial(x, y)
				yx := serial(y, x)
				// The serial run of the other order names the answers by command, not by place.
				yx.a, yx.b = yx.b, yx.a
				for round := range rounds() {
					w.reset()
					var got result
					var wg sync.WaitGroup
					start := make(chan struct{})
					wg.Add(2)
					go func() { defer wg.Done(); <-start; got.a = run(x, w.svc, &retries, &mu) }()
					go func() { defer wg.Done(); <-start; got.b = run(y, w.svc, &retries, &mu) }()
					close(start)
					wg.Wait()
					got.state = w.fingerprint()
					mu.Lock()
					runs++
					mu.Unlock()
					if bad := w.invariants(); len(bad) > 0 {
						t.Fatalf("round %d: the state broke its invariants: %v\n%s", round, bad, got)
					}
					if got != xy && got != yx {
						t.Fatalf("round %d: the outcome is neither serial order's.\nconcurrent:\n%s\n\nx then y:\n%s\n\ny then x:\n%s", round, got, xy, yx)
					}
				}
			})
		}
	}
	t.Logf("%d concurrent runs of %d pairs; %d answers were retried after a version race", runs, len(cmds)*(len(cmds)+1)/2, retries)
}
