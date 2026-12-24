package usecases_test

import (
	"context"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/policy"
)

// A site that never stored a policy has the default, at version 0, with both switches off.
func TestGetSitePolicyReturnsTheDefaultWhenNoneIsStored(t *testing.T) {
	f := newFixture(t)
	got, err := f.svc.GetSitePolicy(context.Background(), site)
	f.must(err)
	want := views.PolicyView{Site: site, InspectionValidityHours: 8, SessionMaxHours: 12}
	if got != want || got.LicenceCheck || got.PreUseGate || got.InspectionValidityHours != 8 || got.SessionMaxHours != 12 || got.Version != 0 {
		t.Fatalf("GetSitePolicy = %+v, want the default %+v", got, want)
	}
	_, err = f.svc.GetSitePolicy(context.Background(), " ")
	wantSlug(t, "malformed site", err, "invalid-unit")
}

func TestChangeSitePolicyStoresAndVersions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first, err := f.sitePolicy(false, true, 4, 6)
	f.must(err)
	if first.Version != 1 || !first.PreUseGate || first.InspectionValidityHours != 4 || first.SessionMaxHours != 6 || first.LicenceCheck {
		t.Fatalf("first change = %+v", first)
	}
	if got, _ := f.svc.GetSitePolicy(ctx, site); got != first {
		t.Fatalf("GetSitePolicy = %+v, want what was stored %+v", got, first)
	}
	again, err := f.sitePolicy(false, true, 4, 6)
	f.must(err)
	if again != first {
		t.Fatalf("settings that equal the stored ones changed the policy: %+v", again)
	}
	second, err := f.sitePolicy(false, false, 4, 6)
	f.must(err)
	if second.Version != 2 || second.PreUseGate {
		t.Fatalf("second change = %+v", second)
	}
	if got := f.events(); len(got) != 0 {
		t.Fatalf("a policy change raised %v: nothing consumes the policy", got)
	}
	if other, _ := f.svc.GetSitePolicy(ctx, "WH2"); other.Version != 0 || other.PreUseGate {
		t.Fatalf("another site's policy changed: %+v", other)
	}
}

// The caller says which version of the policy it read; another stored version is refused before anything else.
func TestChangeSitePolicyVersionGuard(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, err := f.sitePolicy(false, true, 8, 12)
	f.must(err)
	bad := usecases.ChangePolicyInput{Site: site, PreUseGate: false, InspectionValidityHours: 0, SessionMaxHours: 12, ExpectedVersion: 7}
	_, err = f.svc.ChangeSitePolicy(ctx, bad)
	isErr(t, "stale version", err, repository.ErrConcurrentUpdate)
	wantSlug(t, "stale version", err, "concurrent-update")
	bad.ExpectedVersion = 0
	_, err = f.svc.ChangeSitePolicy(ctx, bad)
	wantSlug(t, "a version of a site that stored none", err, "concurrent-update")
	if got, _ := f.svc.GetSitePolicy(ctx, site); got.Version != 1 || !got.PreUseGate {
		t.Fatalf("a refused change moved the policy: %+v", got)
	}
}

func TestChangeSitePolicyRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for name, in := range map[string]usecases.ChangePolicyInput{
		"no validity":      {Site: site, InspectionValidityHours: 0, SessionMaxHours: 12},
		"validity over 24": {Site: site, InspectionValidityHours: 25, SessionMaxHours: 12},
		"no cap":           {Site: site, InspectionValidityHours: 8, SessionMaxHours: 0},
		"cap over 24":      {Site: site, InspectionValidityHours: 8, SessionMaxHours: 25},
	} {
		_, err := f.svc.ChangeSitePolicy(ctx, in)
		isErr(t, name, err, policy.ErrInvalidPolicy)
		wantSlug(t, name, err, "invalid-policy")
		if p, _ := usecases.Describe(err); !p.Final {
			t.Errorf("%s: a policy that is out of range is a final refusal", name)
		}
	}
	_, err := f.svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: " ", InspectionValidityHours: 8, SessionMaxHours: 12})
	wantSlug(t, "malformed site", err, "invalid-unit")
	if got, _ := f.svc.GetSitePolicy(ctx, site); got.Version != 0 {
		t.Fatalf("a refused change stored a policy: %+v", got)
	}
}

// The licence check cannot be turned on before the feed delivered: the empty copy would refuse every powered truck.
// It is retryable, and the guard is lifted by the first applied event. Turning it off is always allowed.
func TestTheLicenceCheckNeedsALiveFeed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, err := f.sitePolicy(true, false, 8, 12)
	isErr(t, "feed not live", err, policy.ErrLicenceFeedNotLive)
	wantSlug(t, "feed not live", err, "licence-feed-not-live")
	if p, _ := usecases.Describe(err); p.Final {
		t.Fatal("the feed may start: the refusal must be retryable")
	}
	// Other settings are fine while the feed is silent.
	if got, err := f.sitePolicy(false, true, 8, 12); err != nil || got.LicenceCheck {
		t.Fatalf("a change that leaves the check off = %+v, %v", got, err)
	}
	// A stale event does not count: nothing was applied. An applied one does.
	f.licenceFeedLive()
	got, err := f.sitePolicy(true, true, 8, 12)
	if err != nil || !got.LicenceCheck || got.Version != 2 {
		t.Fatalf("with a live feed = %+v, %v", got, err)
	}
	off, err := f.sitePolicy(false, true, 8, 12)
	if err != nil || off.LicenceCheck {
		t.Fatalf("turning the check off = %+v, %v", off, err)
	}
	if _, err := f.svc.GetSitePolicy(ctx, site); err != nil {
		t.Fatal(err)
	}
}

// Legacy unchanged: with no stored policy a site's registration, sign-on and inspections behave as before the
// policy existed, which the rest of the suite shows; here, that reading the policy stores nothing.
func TestReadingThePolicyStoresNothing(t *testing.T) {
	f := newFixture(t)
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	f.signOn("RT-01")
	if _, err := f.store.Policies().Get(context.Background(), site); err == nil {
		t.Fatal("using a site stored a policy for it")
	}
}

// Changing a site that stored nothing to the settings it has already stores nothing: the default is not a row.
func TestChangingToTheDefaultStoresNothing(t *testing.T) {
	f := newFixture(t)
	got, err := f.sitePolicy(false, false, 8, 12)
	f.must(err)
	if got.Version != 0 {
		t.Fatalf("policy = %+v, want the default at version 0", got)
	}
	if _, err := f.store.Policies().Get(context.Background(), site); err == nil {
		t.Fatal("a change to the default stored a row")
	}
}
