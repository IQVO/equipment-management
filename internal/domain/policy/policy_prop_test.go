package policy_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/policy"
)

func drawSettings(t *rapid.T) policy.Settings {
	return policy.Settings{
		LicenceCheck: rapid.Bool().Draw(t, "licence"), PreUseGate: rapid.Bool().Draw(t, "gate"),
		InspectionValidityHours: rapid.IntRange(-2, 27).Draw(t, "validity"), SessionMaxHours: rapid.IntRange(-2, 27).Draw(t, "cap"),
	}
}

// refValid is the range rule of the design, written out again independently of the package.
func refValid(s policy.Settings) bool {
	return s.InspectionValidityHours >= 1 && s.InspectionValidityHours <= 24 && s.SessionMaxHours >= 1 && s.SessionMaxHours <= 24
}

// policyHarness holds a policy and the reference it is checked against: the settings and the version.
type policyHarness struct {
	p        *policy.Policy
	settings policy.Settings
	version  int64
	ran      map[string]int
}

// change draws a PUT and checks the outcome against the reference: an invalid value is refused first, a licence
// check turned on without a live feed second, an identical value is no change, anything else replaces the
// settings and adds one to the version. A refusal changes nothing.
func (h *policyHarness) change(t *rapid.T) {
	s, live := drawSettings(t), rapid.Bool().Draw(t, "feedLive")
	if rapid.Bool().Draw(t, "repeatCurrent") {
		s = h.settings
	}
	changed, err := h.p.Change(s, live)
	switch {
	case !refValid(s):
		h.ran["invalid"]++
		h.want(t, s, changed, err, false, policy.ErrInvalidPolicy)
	case s.LicenceCheck && !h.settings.LicenceCheck && !live:
		h.ran["feed-not-live"]++
		h.want(t, s, changed, err, false, policy.ErrLicenceFeedNotLive)
	case s == h.settings:
		h.ran["unchanged"]++
		h.want(t, s, changed, err, false, nil)
	default:
		h.ran["changed"]++
		if s.LicenceCheck {
			h.ran["licence-on-changed"]++
		}
		h.want(t, s, changed, err, true, nil)
		h.settings, h.version = s, h.version+1
	}
}

func (h *policyHarness) want(t *rapid.T, s policy.Settings, changed bool, err error, wantChanged bool, wantErr error) {
	if changed != wantChanged || !errors.Is(err, wantErr) || (wantErr == nil && err != nil) {
		t.Fatalf("Change(%+v) = %v, %v; want changed %v, error %v", s, changed, err, wantChanged, wantErr)
	}
}

func (h *policyHarness) check(t *rapid.T) {
	if h.p.Settings() != h.settings || int64(h.p.Version()) != h.version {
		t.Fatalf("policy = %+v v%d, model %+v v%d", h.p.Settings(), h.p.Version(), h.settings, h.version)
	}
	back, err := policy.Restore(h.p.Snapshot())
	if err != nil || back.Settings() != h.p.Settings() || back.Version() != h.p.Version() {
		t.Fatalf("Restore(Snapshot) = %+v, %v", back, err)
	}
}

func runPolicyModel(t *rapid.T, ran map[string]int) {
	p, err := policy.Default("WH1")
	if err != nil {
		t.Fatal(err)
	}
	h := &policyHarness{p: p, settings: policy.DefaultSettings(), ran: ran}
	t.Repeat(map[string]func(*rapid.T){"change": h.change, "": h.check})
}

func TestPropPolicyAgainstAModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runPolicyModel(t, map[string]int{}) })
}

// TestPropPolicyModelCoverage asserts the generators reach every branch of the reference.
func TestPropPolicyModelCoverage(t *testing.T) {
	ran := map[string]int{}
	rapid.Check(t, func(t *rapid.T) { runPolicyModel(t, ran) })
	for _, branch := range []string{"invalid", "feed-not-live", "unchanged", "changed", "licence-on-changed"} {
		if ran[branch] == 0 {
			t.Errorf("the model test never reached %s", branch)
		}
	}
}
