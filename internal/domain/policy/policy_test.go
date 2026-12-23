package policy_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func mustDefault(t *testing.T) *policy.Policy {
	t.Helper()
	p, err := policy.Default("WH1")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A site with no stored policy behaves as it did before the policy existed: both switches off.
func TestNoPolicyIsLegacyBehaviour(t *testing.T) {
	p := mustDefault(t)
	if p.LicenceCheck() || p.PreUseGate() || p.InspectionValidityHours() != 8 || p.SessionMaxHours() != 12 || p.Version() != 0 || p.Site() != "WH1" {
		t.Fatalf("defaults = licence %v gate %v validity %d cap %d version %d site %s", p.LicenceCheck(), p.PreUseGate(), p.InspectionValidityHours(), p.SessionMaxHours(), p.Version(), p.Site())
	}
	if p.InspectionValidity() != 8*time.Hour || p.SessionMax() != 12*time.Hour {
		t.Fatalf("durations = %v %v", p.InspectionValidity(), p.SessionMax())
	}
	if policy.DefaultSettings() != p.Settings() {
		t.Fatalf("DefaultSettings = %+v, the policy holds %+v", policy.DefaultSettings(), p.Settings())
	}
}

func TestDefaultRefusesAnInvalidSite(t *testing.T) {
	for _, site := range []string{"", " ", "a\x00"} {
		if _, err := policy.Default(shared.SiteCode(site)); err == nil {
			t.Errorf("Default(%q) was accepted", site)
		}
	}
}

func TestChangeSettings(t *testing.T) {
	p := mustDefault(t)
	want := policy.Settings{LicenceCheck: false, PreUseGate: true, InspectionValidityHours: 4, SessionMaxHours: 24}
	changed, err := p.Change(want, false)
	if err != nil || !changed || p.Settings() != want || p.Version() != 1 {
		t.Fatalf("Change = %v, %v; settings %+v version %d", changed, err, p.Settings(), p.Version())
	}
	changed, err = p.Change(want, false)
	if err != nil || changed || p.Version() != 1 {
		t.Fatalf("the same settings again = %v, %v, version %d; want no change", changed, err, p.Version())
	}
}

func TestChangeRefusesInvalidSettings(t *testing.T) {
	for name, s := range map[string]policy.Settings{
		"validity 0":      {InspectionValidityHours: 0, SessionMaxHours: 12},
		"validity 25":     {InspectionValidityHours: 25, SessionMaxHours: 12},
		"validity -1":     {InspectionValidityHours: -1, SessionMaxHours: 12},
		"cap 0":           {InspectionValidityHours: 8, SessionMaxHours: 0},
		"cap 25":          {InspectionValidityHours: 8, SessionMaxHours: 25},
		"invalid first":   {LicenceCheck: true, InspectionValidityHours: 99, SessionMaxHours: 12},
		"both zero value": {},
	} {
		t.Run(name, func(t *testing.T) {
			p := mustDefault(t)
			changed, err := p.Change(s, true)
			if !errors.Is(err, policy.ErrInvalidPolicy) || changed || p.Version() != 0 || p.Settings() != policy.DefaultSettings() {
				t.Fatalf("Change(%+v) = %v, %v; version %d", s, changed, err, p.Version())
			}
		})
	}
}

func TestSettingsBounds(t *testing.T) {
	for h := 1; h <= 24; h++ {
		if !(policy.Settings{InspectionValidityHours: h, SessionMaxHours: h}).Valid() {
			t.Errorf("%d hours refused", h)
		}
	}
}

// The licence check cannot be turned on while the licence feed has never delivered: an empty copy would fail
// closed and lock every powered truck by configuration.
func TestLicenceCheckNeedsALiveFeed(t *testing.T) {
	on := policy.DefaultSettings()
	on.LicenceCheck = true
	p := mustDefault(t)
	changed, err := p.Change(on, false)
	if !errors.Is(err, policy.ErrLicenceFeedNotLive) || changed || p.LicenceCheck() || p.Version() != 0 {
		t.Fatalf("Change = %v, %v; licence %v version %d", changed, err, p.LicenceCheck(), p.Version())
	}
	if changed, err = p.Change(on, true); err != nil || !changed || !p.LicenceCheck() || p.Version() != 1 {
		t.Fatalf("with a live feed: %v, %v", changed, err)
	}
	// Turning it off needs no feed; other changes while it is on do not need one either.
	other := on
	other.PreUseGate = true
	if changed, err = p.Change(other, false); err != nil || !changed {
		t.Fatalf("a change that leaves the licence check on, feed not live: %v, %v", changed, err)
	}
	off := other
	off.LicenceCheck = false
	if changed, err = p.Change(off, false); err != nil || !changed || p.LicenceCheck() {
		t.Fatalf("turning the licence check off: %v, %v", changed, err)
	}
}

func TestInvalidSettingsAreReportedBeforeTheFeedGuard(t *testing.T) {
	p := mustDefault(t)
	_, err := p.Change(policy.Settings{LicenceCheck: true, InspectionValidityHours: 99, SessionMaxHours: 12}, false)
	if !errors.Is(err, policy.ErrInvalidPolicy) || errors.Is(err, policy.ErrLicenceFeedNotLive) {
		t.Fatalf("err = %v, want ErrInvalidPolicy", err)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	p := mustDefault(t)
	if _, err := p.Change(policy.Settings{PreUseGate: true, InspectionValidityHours: 2, SessionMaxHours: 6}, false); err != nil {
		t.Fatal(err)
	}
	back, err := policy.Restore(p.Snapshot())
	if err != nil || !reflect.DeepEqual(back.Snapshot(), p.Snapshot()) || back.Version() != 1 {
		t.Fatalf("Restore(Snapshot) = %+v, %v", back, err)
	}
}

func TestRestoreChecksEveryInvariant(t *testing.T) {
	good := policy.Snapshot{Site: "WH1", InspectionValidityHours: 8, SessionMaxHours: 12, Version: 0}
	if _, err := policy.Restore(good); err != nil {
		t.Fatalf("the defaults at version 0 were refused: %v", err)
	}
	for name, mutate := range map[string]func(*policy.Snapshot){
		"blank site":            func(s *policy.Snapshot) { s.Site = "" },
		"untrimmed site":        func(s *policy.Snapshot) { s.Site = " WH1" },
		"validity 0":            func(s *policy.Snapshot) { s.InspectionValidityHours = 0 },
		"cap 25":                func(s *policy.Snapshot) { s.SessionMaxHours = 25 },
		"negative version":      func(s *policy.Snapshot) { s.Version = -1 },
		"version 0 not default": func(s *policy.Snapshot) { s.PreUseGate = true },
	} {
		t.Run(name, func(t *testing.T) {
			s := good
			mutate(&s)
			if _, err := policy.Restore(s); !errors.Is(err, policy.ErrInvalidSnapshot) {
				t.Fatalf("Restore(%+v) = %v, want ErrInvalidSnapshot", s, err)
			}
		})
	}
	// Defaults at a later version are a policy somebody set back to the defaults.
	back := good
	back.Version = 3
	if _, err := policy.Restore(back); err != nil {
		t.Fatalf("defaults at version 3 were refused: %v", err)
	}
}
