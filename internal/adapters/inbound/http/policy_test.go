package http_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

const policyPath = "/sites/WH1/equipment-policy"

func TestASiteWithNoPolicyReadsTheDefault(t *testing.T) {
	f := newFixture(t)
	a := f.get(policyPath)
	m := a.json(t)
	if a.status != 200 || m["site"] != "WH1" || m["licence_check"] != false || m["pre_use_gate"] != false ||
		m["inspection_validity_hours"] != float64(8) || m["session_max_hours"] != float64(12) || m["version"] != float64(0) {
		t.Fatalf("default = %d %s", a.status, a.body)
	}
	if got := f.get("/sites/WH2/equipment-policy").json(t)["site"]; got != "WH2" {
		t.Fatalf("another site's default = %v", got)
	}
}

func TestReplacingThePolicyUnderTheVersionTheCallerRead(t *testing.T) {
	f := newFixture(t)
	a := f.put(policyPath, policyBody(false, true, 10, 14, 0))
	m := a.json(t)
	if a.status != 200 || m["pre_use_gate"] != true || m["inspection_validity_hours"] != float64(10) || m["session_max_hours"] != float64(14) || m["version"] != float64(1) {
		t.Fatalf("PUT = %d %s", a.status, a.body)
	}
	if got := f.get(policyPath); string(got.body) != string(a.body) {
		t.Fatalf("GET = %s, want %s", got.body, a.body)
	}
	// Another version than the stored one is a concurrent update (RETRYABLE: read again).
	if stale := f.put(policyPath, policyBody(false, false, 8, 12, 0)); stale.status != 409 || stale.slug(t) != "concurrent-update" {
		t.Fatalf("stale version = %d %s", stale.status, stale.body)
	}
	// Equal settings change nothing: 200, the same version, nothing stored.
	same := f.put(policyPath, policyBody(false, true, 10, 14, 1))
	if same.status != 200 || same.json(t)["version"] != float64(1) {
		t.Fatalf("equal settings = %d %s", same.status, same.body)
	}
	next := f.put(policyPath, policyBody(false, false, 10, 14, 1))
	if next.status != 200 || next.json(t)["version"] != float64(2) || next.json(t)["pre_use_gate"] != false {
		t.Fatalf("a change = %d %s", next.status, next.body)
	}
	if got := strings.Join(f.store.EventNames(), ","); got != "" {
		t.Fatalf("a policy change raised events: %s (no consumer needs the policy)", got)
	}
}

func TestEveryRefusalOfThePolicyRoutes(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		name, method, target, body string
		status                     int
		slug                       string
	}{
		{"validity hours of zero", "PUT", policyPath, policyBody(false, false, 0, 12, 0), 422, "invalid-policy"},
		{"validity hours over 24", "PUT", policyPath, policyBody(false, false, 25, 12, 0), 422, "invalid-policy"},
		{"a session cap of zero", "PUT", policyPath, policyBody(false, false, 8, 0, 0), 422, "invalid-policy"},
		{"a session cap over 24", "PUT", policyPath, policyBody(false, false, 8, 25, 0), 422, "invalid-policy"},
		{"the licence check before the feed delivered", "PUT", policyPath, policyBody(true, false, 8, 12, 0), 409, "licence-feed-not-live"},
		{"no version", "PUT", policyPath, `{"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12}`, 400, "malformed-request-body"},
		{"no licence_check", "PUT", policyPath, `{"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12,"version":0}`, 400, "malformed-request-body"},
		{"no pre_use_gate", "PUT", policyPath, `{"licence_check":false,"inspection_validity_hours":8,"session_max_hours":12,"version":0}`, 400, "malformed-request-body"},
		{"no validity hours", "PUT", policyPath, `{"licence_check":false,"pre_use_gate":false,"session_max_hours":12,"version":0}`, 400, "malformed-request-body"},
		{"no session cap", "PUT", policyPath, `{"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"version":0}`, 400, "malformed-request-body"},
		{"a member the schema does not name", "PUT", policyPath, `{"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12,"version":0,"site":"WH1"}`, 400, "malformed-request-body"},
		{"a number for a switch", "PUT", policyPath, `{"licence_check":1,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12,"version":0}`, 400, "malformed-request-body"},
		{"a bad site on a read", "GET", "/sites/%20WH1/equipment-policy", ``, 400, "invalid-path-parameter"},
		{"a bad site on a replacement", "PUT", "/sites/%20WH1/equipment-policy", policyBody(false, false, 8, 12, 0), 400, "invalid-path-parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			var a answer
			if tc.method == "GET" {
				a = f.get(tc.target)
			} else {
				a = f.put(tc.target, tc.body)
			}
			if a.status != tc.status || a.slug(t) != tc.slug {
				t.Fatalf("%s %s = %d %s, want %d %s", tc.method, tc.target, a.status, a.body, tc.status, tc.slug)
			}
		})
	}
	if got := f.get(policyPath).json(t)["version"]; got != float64(0) {
		t.Fatalf("a refused policy was stored: version %v", got)
	}
}

// licence-feed-not-live is RETRYABLE: the feed may start. Nothing is stored under the key, and once the copy has been
// fed the same request under the same key runs.
func TestTheLicenceCheckIsAllowedOnceTheFeedHasDelivered(t *testing.T) {
	f := newFixture(t)
	body := policyBody(true, false, 8, 12, 0)
	if a := f.withKey("PUT", policyPath, body, "pol-1"); a.status != 409 || a.slug(t) != "licence-feed-not-live" {
		t.Fatalf("before the feed = %d %s", a.status, a.body)
	}
	if _, err := f.svc.ApplyLicenceGrant(context.Background(), usecases.GrantInput{AssociateID: "A-1", Qualification: "reach-truck", ValidFrom: t0.Add(-time.Hour), Version: 1}); err != nil {
		t.Fatal(err)
	}
	if a := f.withKey("PUT", policyPath, body, "pol-1"); a.status != 200 || a.header.Get("Idempotency-Replayed") != "" || a.json(t)["licence_check"] != true {
		t.Fatalf("after the feed = %d %v %s", a.status, a.header, a.body)
	}
}

// The FINAL refusal of a policy replays under its key; the success replays byte for byte.
func TestPolicyAnswersReplayByTheirClass(t *testing.T) {
	f := newFixture(t)
	bad := policyBody(false, false, 0, 12, 0)
	first := f.withKey("PUT", policyPath, bad, "pol-bad")
	second := f.withKey("PUT", policyPath, bad, "pol-bad")
	if first.status != 422 || second.status != 422 || second.header.Get("Idempotency-Replayed") != "true" || string(second.body) != string(first.body) {
		t.Fatalf("FINAL refusal: %d then %d %v", first.status, second.status, second.header)
	}
	ok := policyBody(false, true, 8, 12, 0)
	a := f.withKey("PUT", policyPath, ok, "pol-ok")
	b := f.withKey("PUT", policyPath, ok, "pol-ok")
	if a.status != 200 || b.status != 200 || b.header.Get("Idempotency-Replayed") != "true" || string(b.body) != string(a.body) {
		t.Fatalf("success replay: %d then %d %v", a.status, b.status, b.header)
	}
}

func TestAPolicyReplacementWithoutAKeyIsRefused(t *testing.T) {
	f := newFixture(t)
	if a := f.do("PUT", policyPath, policyBody(false, false, 8, 12, 0)); a.status != 400 || a.slug(t) != "idempotency-key-required" {
		t.Fatalf("no key = %d %s", a.status, a.body)
	}
}

// The cap the policy sets is the cap the sweep applies: the REST surface and the sweep agree on the site's policy.
func TestThePolicyCapGovernsTheSweep(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	f.put(policyPath, policyBody(false, false, 8, 2, 0))
	loc := f.signOn("RT-01", "A-1").header.Get("Location")
	f.clock.Advance(3 * time.Hour)
	if got, err := f.svc.SweepSessions(context.Background(), 0); err != nil || got.Ended != 1 {
		t.Fatalf("sweep = %+v, %v", got, err)
	}
	if s := f.get(loc).json(t); s["status"] != "ENDED" || s["ended_reason"] != "SESSION_EXPIRED" {
		t.Fatalf("session = %v", s)
	}
}
