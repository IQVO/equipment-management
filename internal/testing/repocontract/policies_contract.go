package repocontract

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/policy"
)

// RunPolicyRepoContract runs the contract of ports.PolicyRepo.
func RunPolicyRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"policies-miss-is-not-found": policyMiss, "policies-round-trip": policyRoundTrip, "policies-version-guard": policyVersionGuard,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

// changed returns the default policy of the site with the settings applied, at version 1.
func changed(t *testing.T, s policy.Settings) *policy.Policy {
	t.Helper()
	p, err := policy.Default(site)
	must(t, err)
	if ok, err := p.Change(s, false); err != nil || !ok {
		t.Fatalf("Change(%+v) = %v, %v", s, ok, err)
	}
	return p
}

func policyMiss(t *testing.T, e Env) {
	if _, err := e.Policies.Get(context.Background(), site); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Get of a site with no stored policy = %v, want ErrNotFound", err)
	}
}

func policyRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	p := changed(t, policy.Settings{PreUseGate: true, InspectionValidityHours: 24, SessionMaxHours: 6})
	must(t, e.Policies.Save(ctx, p, 0))
	got, err := e.Policies.Get(ctx, site)
	if err != nil || got.Snapshot() != p.Snapshot() {
		t.Fatalf("Get = %+v, %v; want %+v", got, err, p.Snapshot())
	}
	if _, err := e.Policies.Get(ctx, "WH2"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("another site's policy = %v, want ErrNotFound", err)
	}
}

func policyVersionGuard(t *testing.T, e Env) {
	ctx := context.Background()
	p := changed(t, policy.Settings{PreUseGate: true, InspectionValidityHours: 8, SessionMaxHours: 12})
	must(t, e.Policies.Save(ctx, p, 0))
	if err := e.Policies.Save(ctx, p, 0); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an insert over a stored policy = %v, want ErrConcurrentUpdate", err)
	}
	if ok, err := p.Change(policy.Settings{PreUseGate: true, InspectionValidityHours: 4, SessionMaxHours: 12}, false); err != nil || !ok {
		t.Fatalf("Change = %v, %v", ok, err)
	}
	if err := e.Policies.Save(ctx, p, 9); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("Save over a stale version = %v, want ErrConcurrentUpdate", err)
	}
	must(t, e.Policies.Save(ctx, p, 1))
	if got, _ := e.Policies.Get(ctx, site); got.Version() != 2 || got.InspectionValidityHours() != 4 {
		t.Fatalf("the update is not stored: %+v", got.Snapshot())
	}
	if err := e.Policies.Save(ctx, changed(t, policy.Settings{InspectionValidityHours: 8, SessionMaxHours: 12, PreUseGate: true}), 1); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("the same expectation twice = %v, want ErrConcurrentUpdate", err)
	}
}
