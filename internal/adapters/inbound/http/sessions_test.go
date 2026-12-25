package http_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func TestSigningOnStartsASessionAndAnswers201Then200(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	a := f.post("/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1","station_id":"PACK-04"}`)
	m := a.json(t)
	id := memory.SeqSessionID(1).String()
	if a.status != 201 || a.header.Get("Location") != "/equipment-sessions/"+id {
		t.Fatalf("sign-on = %d %v %s", a.status, a.header, a.body)
	}
	wantMembers(t, m, map[string]any{
		"session_id": id, "unit_id": memory.SeqUnitID(1).String(), "site": "WH1", "unit_code": "RT-01", "type_code": "reach-truck",
		"associate_id": "A-1", "station_id": "PACK-04", "status": "ACTIVE", "started_at": "2026-12-20T12:00:00Z", "version": float64(1),
	})
	if caps := m["capabilities"].([]any); len(caps) != 2 || caps[0] != "access:lift-high" || caps[1] != "equip:reach-truck" {
		t.Errorf("capabilities = %v", caps)
	}
	// The session snapshots the two limits a consumer needs; the lift height stays with the type.
	wantMembers(t, m["limits"].(map[string]any), map[string]any{"max_load_kg": float64(2500), "positions": float64(1)})
	wantAbsent(t, m["limits"].(map[string]any), "max_lift_height_m")
	wantAbsent(t, m, "ended_at", "ended_reason")
	if got := f.unitStatus("RT-01"); got != "IN_USE" {
		t.Fatalf("unit = %s", got)
	}
	// The same associate on the same unit again, under a NEW key: the session that exists, 200, nothing written.
	events := len(f.store.EventNames())
	again := f.post("/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1"}`)
	if again.status != 200 || again.header.Get("Location") != "" || string(again.body) != string(a.body) || len(f.store.EventNames()) != events {
		t.Fatalf("same pair again = %d %v %s (events %d -> %d)", again.status, again.header, again.body, events, len(f.store.EventNames()))
	}
}

func TestSignOnEventsComeSessionFirstThenTheUnit(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	before := len(f.store.EventNames())
	f.signOn("RT-01", "A-1")
	names := f.store.EventNames()[before:]
	if len(names) != 2 || names[0] != "SignedOn" || names[1] != "AvailabilityChanged" {
		t.Fatalf("events = %v", names)
	}
}

// Legacy: a site with no policy signs a unit on with no licence copy and no inspection.
func TestASiteWithNoPolicySignsOnWithoutInspectionOrLicence(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	if a := f.signOn("RT-01", "A-1"); a.status != 201 {
		t.Fatalf("sign-on = %d %s", a.status, a.body)
	}
}

func TestOneAssociateOneUnitAndOneUnitOneAssociate(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01", "RT-02")
	f.signOn("RT-01", "A-1")
	if a := f.signOn("RT-01", "A-2"); a.status != 409 || a.slug(t) != "unit-in-use" {
		t.Fatalf("two associates on one unit = %d %s", a.status, a.body)
	}
	if a := f.signOn("RT-02", "A-1"); a.status != 409 || a.slug(t) != "associate-already-signed-on" {
		t.Fatalf("one associate on two units = %d %s", a.status, a.body)
	}
	if got := f.unitStatus("RT-02"); got != "AVAILABLE" {
		t.Fatalf("a refused sign-on moved the unit: %s", got)
	}
}

func TestEveryRefusalOfSigningOn(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01", "RT-02", "RT-03")
	f.post("/sites/WH1/equipment-units/RT-02/out-of-service-periods", `{"reason":"REPAIR"}`)
	f.post("/sites/WH1/equipment-units/RT-03/charging-starts", "")
	for _, tc := range []struct {
		name, target, body string
		status             int
		slug               string
	}{
		{"a unit that is not registered", "/sites/WH1/equipment-units/NOPE/sessions", `{"associate_id":"A-1"}`, 404, "not-found"},
		{"a unit out of service", "/sites/WH1/equipment-units/RT-02/sessions", `{"associate_id":"A-1"}`, 409, "unit-out-of-service"},
		{"a unit charging", "/sites/WH1/equipment-units/RT-03/sessions", `{"associate_id":"A-1"}`, 409, "unit-not-available"},
		{"no associate", "/sites/WH1/equipment-units/RT-01/sessions", `{}`, 422, "invalid-associate-id"},
		{"an associate with a control character", "/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A\u00071"}`, 422, "invalid-associate-id"},
		{"a station with a control character", "/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1","station_id":"PACK\u000704"}`, 422, "invalid-station-id"},
		{"an empty station (named but empty is not absent)", "/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1","station_id":""}`, 422, "invalid-station-id"},
		{"a null station (named but null is not absent)", "/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1","station_id":null}`, 422, "invalid-station-id"},
		{"a member the schema does not name", "/sites/WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1","name":"Ana"}`, 400, "malformed-request-body"},
		{"a bad unit code", "/sites/WH1/equipment-units/-bad/sessions", `{"associate_id":"A-1"}`, 400, "invalid-path-parameter"},
		{"a bad site", "/sites/%20WH1/equipment-units/RT-01/sessions", `{"associate_id":"A-1"}`, 400, "invalid-path-parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			a := f.post(tc.target, tc.body)
			if a.status != tc.status || a.slug(t) != tc.slug {
				t.Fatalf("POST %s = %d %s, want %d %s", tc.target, a.status, a.body, tc.status, tc.slug)
			}
		})
	}
	if got := pageMembers(t, f.get("/sites/WH1/equipment-sessions"), "session_id"); got != "" {
		t.Fatalf("a refused sign-on stored a session: %q", got)
	}
}

// The pre-use gate: a unit that awaits its inspection is refused, a fresh pass signs on, a stale one is refused with
// the instant it stopped holding.
func TestTheGateRefusesAnUnInspectedAndAStaleUnitAndAFreshOneSignsOn(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01", "RT-02")
	a := f.signOn("RT-01", "A-1")
	if a.status != 409 || a.slug(t) != "inspection-required" {
		t.Fatalf("an uninspected unit = %d %s", a.status, a.body)
	}
	if _, has := a.json(t)["inspection_valid_until"]; has {
		t.Fatalf("no pass, no validity: %s", a.body)
	}
	f.inspect("RT-01", allOK)
	f.inspect("RT-02", allOK)
	f.clock.Advance(7 * time.Hour)
	if fresh := f.signOn("RT-01", "A-1"); fresh.status != 201 {
		t.Fatalf("a fresh pass = %d %s", fresh.status, fresh.body)
	}
	f.clock.Advance(2 * time.Hour) // 9 hours after the pass; the window is 8
	stale := f.signOn("RT-02", "A-2")
	if stale.status != 409 || stale.slug(t) != "inspection-required" || stale.json(t)["inspection_valid_until"] != "2026-12-20T20:00:00Z" {
		t.Fatalf("a stale pass = %d %s", stale.status, stale.body)
	}
}

// A failed inspection takes the unit out of service, so signing on is refused.
func TestAFailedInspectionRefusesTheSignOn(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01")
	f.inspect("RT-01", hornBad)
	if a := f.signOn("RT-01", "A-1"); a.status != 409 || a.slug(t) != "unit-out-of-service" {
		t.Fatalf("sign-on = %d %s", a.status, a.body)
	}
}

// The licence checks are reachable over HTTP once the copy is fed (here through the use case, as the feed will).
func TestTheLicenceRefusalsWhenTheSiteChecksLicences(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	ctx := context.Background()
	grant := func(who string, from time.Time, until time.Time, version int64) {
		t.Helper()
		if _, err := f.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: who, Qualification: "reach-truck", ValidFrom: from, ValidUntil: until, Version: version}); err != nil {
			t.Fatal(err)
		}
	}
	grant("A-ok", t0.Add(-24*time.Hour), time.Time{}, 1)
	grant("A-old", t0.Add(-48*time.Hour), t0.Add(-time.Hour), 1)
	grant("A-soon", t0.Add(time.Hour), time.Time{}, 1)
	if a := f.put("/sites/WH1/equipment-policy", policyBody(true, false, 8, 12, 0)); a.status != 200 {
		t.Fatalf("licence check on = %d %s", a.status, a.body)
	}
	for who, slug := range map[string]string{"A-none": "licence-missing", "A-old": "licence-expired", "A-soon": "licence-not-yet-valid"} {
		if a := f.signOn("RT-01", who); a.status != 409 || a.slug(t) != slug {
			t.Errorf("%s = %d %s, want %s", who, a.status, a.body, slug)
		}
	}
	if a := f.signOn("RT-01", "A-ok"); a.status != 201 {
		t.Fatalf("a valid licence = %d %s", a.status, a.body)
	}
}

func TestSigningOffEndsTheSessionAndIsIdempotentByState(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	on := f.signOn("RT-01", "A-1")
	location := on.header.Get("Location")
	f.clock.Advance(30 * time.Minute)
	off := f.post(location+"/sign-offs", ``)
	m := off.json(t)
	if off.status != 200 || m["status"] != "ENDED" || m["ended_reason"] != "OPERATOR" || m["ended_at"] != "2026-12-20T12:30:00Z" || m["version"] != float64(2) {
		t.Fatalf("sign-off = %d %s", off.status, off.body)
	}
	if got := f.unitStatus("RT-01"); got != "AVAILABLE" {
		t.Fatalf("unit = %s", got)
	}
	events := len(f.store.EventNames())
	// Already ended: the stored session, its first reason, no event, under any key and whatever the body says.
	for _, body := range []string{``, `{}`, `{"reason_code":"SUPERVISOR"}`} {
		again := f.post(location+"/sign-offs", body)
		if again.status != 200 || string(again.body) != string(off.body) {
			t.Fatalf("sign-off again with %q = %d %s", body, again.status, again.body)
		}
	}
	if len(f.store.EventNames()) != events {
		t.Fatalf("a second sign-off raised events: %v", f.store.EventNames()[events:])
	}
	if names := f.store.EventNames(); names[len(names)-2] != "SignedOff" || names[len(names)-1] != "AvailabilityChanged" {
		t.Fatalf("events = %v", names)
	}
}

func TestASupervisorMaySignAnAssociateOff(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	loc := f.signOn("RT-01", "A-1").header.Get("Location")
	if a := f.post(loc+"/sign-offs", `{"reason_code":"SUPERVISOR"}`); a.status != 200 || a.json(t)["ended_reason"] != "SUPERVISOR" {
		t.Fatalf("sign-off = %d %s", a.status, a.body)
	}
}

func TestEveryRefusalOfTheSessionRoutes(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	loc := f.signOn("RT-01", "A-1").header.Get("Location")
	for _, tc := range []struct {
		name, method, target, body string
		status                     int
		slug                       string
	}{
		{"a reason only the system names", "POST", loc + "/sign-offs", `{"reason_code":"SESSION_EXPIRED"}`, 422, "invalid-reason-code"},
		{"a reason nobody names", "POST", loc + "/sign-offs", `{"reason_code":"LUNCH"}`, 422, "invalid-reason-code"},
		{"a free-text reason", "POST", loc + "/sign-offs", `{"reason_code":"the shift is over"}`, 422, "invalid-reason-code"},
		{"a member the schema does not name", "POST", loc + "/sign-offs", `{"reason_code":"OPERATOR","note":"x"}`, 400, "malformed-request-body"},
		{"a session that does not exist", "POST", "/equipment-sessions/" + memory.SeqSessionID(9).String() + "/sign-offs", ``, 404, "not-found"},
		{"an id that is not a session id", "POST", "/equipment-sessions/not-an-id/sign-offs", ``, 404, "not-found"},
		{"read a session that does not exist", "GET", "/equipment-sessions/" + memory.SeqSessionID(9).String(), ``, 404, "not-found"},
		{"read an id that is not a session id", "GET", "/equipment-sessions/not-an-id", ``, 404, "not-found"},
		{"list an unknown parameter", "GET", "/sites/WH1/equipment-sessions?kind=x", ``, 400, "unknown-query-parameter"},
		{"list a status that does not exist", "GET", "/sites/WH1/equipment-sessions?status=PAUSED", ``, 400, "invalid-query"},
		{"list an empty filter", "GET", "/sites/WH1/equipment-sessions?status=", ``, 400, "invalid-query-parameter"},
		{"list a bad associate", "GET", "/sites/WH1/equipment-sessions?associate_id=A%071", ``, 400, "invalid-query-parameter"},
		{"list a bad unit code", "GET", "/sites/WH1/equipment-sessions?unit_code=-bad", ``, 400, "invalid-query-parameter"},
		{"list a unit that is not registered", "GET", "/sites/WH1/equipment-sessions?unit_code=NOPE", ``, 404, "not-found"},
		{"list a limit of zero", "GET", "/sites/WH1/equipment-sessions?limit=0", ``, 400, "invalid-query"},
		{"list a cursor nobody made", "GET", "/sites/WH1/equipment-sessions?cursor=AAAA", ``, 400, "invalid-query"},
		{"list a bad site", "GET", "/sites/%20WH1/equipment-sessions", ``, 400, "invalid-path-parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			var a answer
			if tc.method == "GET" {
				a = f.get(tc.target)
			} else {
				a = f.post(tc.target, tc.body)
			}
			if a.status != tc.status || a.slug(t) != tc.slug {
				t.Fatalf("%s %s = %d %s, want %d %s", tc.method, tc.target, a.status, a.body, tc.status, tc.slug)
			}
		})
	}
	if got := f.get(loc).json(t)["status"]; got != "ACTIVE" {
		t.Fatalf("a refused sign-off ended the session: %v", got)
	}
}

// The sign-on key replays the answer it stored, not a new sign-on: after the sign-off the replay still says what was
// true then (ACTIVE), changes nothing, and the session it names reads ENDED.
func TestReplayAfterSignOffDoesNotSignOnAgain(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	const target = "/sites/WH1/equipment-units/RT-01/sessions"
	const body = `{"associate_id":"A-1"}`
	first := f.withKey("POST", target, body, "signon-1")
	f.post(first.header.Get("Location")+"/sign-offs", ``)
	replay := f.withKey("POST", target, body, "signon-1")
	if replay.status != 201 || replay.header.Get("Idempotency-Replayed") != "true" || string(replay.body) != string(first.body) {
		t.Fatalf("replay = %d %v %s", replay.status, replay.header, replay.body)
	}
	if got := f.get(first.header.Get("Location")).json(t)["status"]; got != "ENDED" {
		t.Fatalf("the session of the replay = %v, want ENDED", got)
	}
	if got := pageMembers(t, f.get("/sites/WH1/equipment-sessions?associate_id=A-1&status=ACTIVE"), "session_id"); got != "" {
		t.Fatalf("the replay signed the associate on: %q", got)
	}
	if got := f.unitStatus("RT-01"); got != "AVAILABLE" {
		t.Fatalf("unit = %s", got)
	}
	// A new key is a new sign-on episode: a new session.
	next := f.withKey("POST", target, body, "signon-2")
	if next.status != 201 || next.json(t)["session_id"] == first.json(t)["session_id"] {
		t.Fatalf("a new key = %d %s", next.status, next.body)
	}
}

// A refusal that depends on state is RETRYABLE: nothing is stored under its key, and the retry runs.
func TestASignOnRefusalIsNotStoredUnderItsKey(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	loc := f.signOn("RT-01", "A-1").header.Get("Location")
	const target = "/sites/WH1/equipment-units/RT-01/sessions"
	if a := f.withKey("POST", target, `{"associate_id":"A-2"}`, "signon-b"); a.status != 409 || a.slug(t) != "unit-in-use" {
		t.Fatalf("unit in use = %d %s", a.status, a.body)
	}
	f.post(loc+"/sign-offs", ``)
	if a := f.withKey("POST", target, `{"associate_id":"A-2"}`, "signon-b"); a.status != 201 || a.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry = %d %v %s, want 201 executed", a.status, a.header, a.body)
	}
}

// A defect report on a unit in use ends the session and the unit leaves service.
func TestADefectReportEndsTheSessionOverHTTP(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	loc := f.signOn("RT-01", "A-1").header.Get("Location")
	if a := f.post("/sites/WH1/equipment-units/RT-01/defect-reports", ""); a.status != 200 || a.json(t)["status"] != "OUT_OF_SERVICE" {
		t.Fatalf("defect report = %d %s", a.status, a.body)
	}
	if s := f.get(loc).json(t); s["status"] != "ENDED" || s["ended_reason"] != "UNIT_OUT_OF_SERVICE" {
		t.Fatalf("session = %v", s)
	}
	// The unit that is not in use is refused with the unit's own word: illegal-transition, not a second spelling.
	if a := f.post("/sites/WH1/equipment-units/RT-01/defect-reports", ""); a.status != 409 || a.slug(t) != "illegal-transition" {
		t.Fatalf("a second defect report = %d %s", a.status, a.body)
	}
}

func TestSessionsAreListedNewestFirstWithFiltersAndPages(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01", "RT-02", "RT-03")
	var ids []string
	for i, c := range []struct{ unit, who string }{{"RT-01", "A-1"}, {"RT-02", "A-2"}, {"RT-03", "A-3"}} {
		f.clock.Advance(time.Minute)
		a := f.signOn(c.unit, c.who)
		if a.status != 201 {
			t.Fatalf("sign-on %d = %d %s", i, a.status, a.body)
		}
		ids = append(ids, a.json(t)["session_id"].(string))
	}
	f.clock.Advance(time.Minute)
	f.post("/equipment-sessions/"+ids[1]+"/sign-offs", ``)
	list := func(q string) string { return pageMembers(t, f.get("/sites/WH1/equipment-sessions"+q), "session_id") }
	if got, want := list(""), ids[2]+","+ids[1]+","+ids[0]; got != want {
		t.Fatalf("all = %s, want %s", got, want)
	}
	for q, want := range map[string]string{
		"?status=ACTIVE":                 ids[2] + "," + ids[0],
		"?status=ENDED":                  ids[1],
		"?associate_id=A-1":              ids[0],
		"?associate_id=A-1&status=ENDED": "",
		"?unit_code=RT-03":               ids[2],
		"?unit_code=RT-03&status=ENDED":  "",
		"?associate_id=A-9":              "",
	} {
		if got := list(q); got != want {
			t.Errorf("%s = %q, want %q", q, got, want)
		}
	}
	first := f.get("/sites/WH1/equipment-sessions?limit=2")
	cursor, _ := first.json(t)["nextCursor"].(string)
	if pageMembers(t, first, "session_id") != ids[2]+","+ids[1] || cursor == "" {
		t.Fatalf("first page = %s", first.body)
	}
	if got := list("?limit=2&cursor=" + cursor); got != ids[0] {
		t.Fatalf("second page = %s", got)
	}
	if got := pageMembers(t, f.get("/sites/WH2/equipment-sessions"), "session_id"); got != "" {
		t.Fatalf("another site's list = %q", got)
	}
}
