package http_test

import (
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
)

func TestAPassingInspectionIsRecordedAndOpensTheUnit(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01")
	if got := f.unitStatus("RT-01"); got != "AWAITING_INSPECTION" {
		t.Fatalf("status before = %s", got)
	}
	a := f.inspect("RT-01", allOK)
	m := a.json(t)
	id := memory.SeqInspectionID(1).String()
	if a.status != 201 || a.header.Get("Location") != "/equipment-inspections/"+id {
		t.Fatalf("inspect = %d %v %s", a.status, a.header, a.body)
	}
	wantMembers(t, m, map[string]any{
		"inspection_id": id, "unit_id": memory.SeqUnitID(1).String(), "site": "WH1", "unit_code": "RT-01", "template_id": "pre-use",
		"template_version": float64(1), "associate_id": "A-1", "result": "PASS", "recorded_at": "2026-12-20T12:00:00Z",
		"unit_status": "AVAILABLE", "unit_version": float64(2), "valid_until": "2026-12-20T20:00:00Z",
	})
	if got := m["answers"].(map[string]any); got["horn"] != "OK" || len(got) != 3 {
		t.Errorf("answers = %v", got)
	}
	for _, k := range []string{"failed_item_codes", "advisory_item_codes"} {
		if got, ok := m[k].([]any); !ok || len(got) != 0 {
			t.Errorf("%s = %v, want an empty array", k, m[k])
		}
	}
	wantMembers(t, f.get("/sites/WH1/equipment-units/RT-01").json(t), map[string]any{
		"status": "AVAILABLE", "last_pass_at": "2026-12-20T12:00:00Z", "inspection_valid_until": "2026-12-20T20:00:00Z",
	})
	names := f.store.EventNames()
	if len(names) < 2 || names[len(names)-2] != "PreUseInspectionRecorded" || names[len(names)-1] != "AvailabilityChanged" {
		t.Fatalf("events = %v", names)
	}
}

// A FAIL is a successful record: 201 with result FAIL, and the unit is out of service whatever the policy says.
func TestAFailingInspectionIsA201AndTakesTheUnitOutOfService(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01") // the gate is off: a FAIL still counts
	a := f.inspect("RT-01", hornBad)
	m := a.json(t)
	if a.status != 201 || m["result"] != "FAIL" || m["unit_status"] != "OUT_OF_SERVICE" || m["unit_version"] != float64(2) {
		t.Fatalf("inspect = %d %s", a.status, a.body)
	}
	if got := m["failed_item_codes"].([]any); len(got) != 1 || got[0] != "horn" {
		t.Fatalf("failed_item_codes = %v", got)
	}
	if _, has := m["valid_until"]; has {
		t.Fatalf("a FAIL has no validity: %s", a.body)
	}
	oos := f.get("/sites/WH1/equipment-units/RT-01").json(t)["out_of_service"].(map[string]any)
	if oos["reason"] != "FAILED_INSPECTION" {
		t.Fatalf("out_of_service = %v", oos)
	}
	if again := f.inspect("RT-01", allOK); again.status != 409 || again.slug(t) != "unit-out-of-service" {
		t.Fatalf("inspect a unit out of service = %d %s", again.status, again.body)
	}
}

func TestAnOptionalDefectIsAdvisoryAndDoesNotFail(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01")
	a := f.inspect("RT-01", `{"associate_id":"A-1","template_version":1,"answers":{"horn":"OK","brakes":"NOT_APPLICABLE","mirror":"DEFECT"}}`)
	m := a.json(t)
	if a.status != 201 || m["result"] != "PASS" || m["advisory_item_codes"].([]any)[0] != "mirror" {
		t.Fatalf("inspect = %d %s", a.status, a.body)
	}
}

func TestEveryRefusalOfTheInspectionRoutes(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01", "RT-02", "RT-03", "RT-04")
	f.defineJack()
	f.registerJack("WH1", "PJ-01")
	f.post("/sites/WH1/equipment-units/RT-02/out-of-service-periods", `{"reason":"REPAIR"}`)
	f.signOn("RT-03", "A-9")
	f.post("/sites/WH1/equipment-units/RT-04/charging-starts", "")
	const unit = "/sites/WH1/equipment-units/RT-01/inspections"
	ok := `"associate_id":"A-1","template_version":1`
	for _, tc := range []struct {
		name, target, body string
		status             int
		slug               string
	}{
		{"a unit that is not registered", "/sites/WH1/equipment-units/NOPE/inspections", allOK, 404, "not-found"},
		{"a unit of a type that needs no check", "/sites/WH1/equipment-units/PJ-01/inspections", allOK, 409, "inspection-not-required"},
		{"a unit out of service", "/sites/WH1/equipment-units/RT-02/inspections", allOK, 409, "unit-out-of-service"},
		{"a unit in use", "/sites/WH1/equipment-units/RT-03/inspections", allOK, 409, "unit-in-use"},
		{"a unit charging", "/sites/WH1/equipment-units/RT-04/inspections", allOK, 409, "unit-not-available"},
		{"another checklist version than the type pins", unit, `{"associate_id":"A-1","template_version":2,"answers":{"horn":"OK","brakes":"OK"}}`, 409, "template-version-stale"},
		{"a required item left out", unit, `{` + ok + `,"answers":{"horn":"OK"}}`, 422, "required-item-unanswered"},
		{"no answers at all", unit, `{` + ok + `}`, 422, "required-item-unanswered"},
		{"an item the checklist does not have", unit, `{` + ok + `,"answers":{"horn":"OK","brakes":"OK","wheels":"OK"}}`, 422, "unknown-item"},
		{"not applicable where the item does not allow it", unit, `{` + ok + `,"answers":{"horn":"NOT_APPLICABLE","brakes":"OK"}}`, 422, "not-applicable-not-allowed"},
		{"an answer that is not a code", unit, `{` + ok + `,"answers":{"horn":"FINE","brakes":"OK"}}`, 422, "invalid-answer"},
		{"an answer that is free text", unit, `{` + ok + `,"answers":{"horn":"the horn is weak","brakes":"OK"}}`, 422, "invalid-answer"},
		{"an associate with a control character", unit, `{"associate_id":"A\u00071","template_version":1,"answers":{"horn":"OK","brakes":"OK"}}`, 422, "invalid-associate-id"},
		{"no associate", unit, `{"template_version":1,"answers":{"horn":"OK","brakes":"OK"}}`, 422, "invalid-associate-id"},
		{"no template version", unit, `{"associate_id":"A-1","answers":{"horn":"OK","brakes":"OK"}}`, 400, "malformed-request-body"},
		{"a member the schema does not name", unit, `{` + ok + `,"answers":{"horn":"OK","brakes":"OK"},"note":"x"}`, 400, "malformed-request-body"},
		{"a photo as an answer", unit, `{` + ok + `,"answers":{"horn":{"photo":"x"},"brakes":"OK"}}`, 400, "malformed-request-body"},
		{"a bad unit code", "/sites/WH1/equipment-units/-bad/inspections", allOK, 400, "invalid-path-parameter"},
		{"a bad site", "/sites/%20WH1/equipment-units/RT-01/inspections", allOK, 400, "invalid-path-parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			a := f.post(tc.target, tc.body)
			if a.status != tc.status || a.slug(t) != tc.slug {
				t.Fatalf("POST %s = %d %s, want %d %s", tc.target, a.status, a.body, tc.status, tc.slug)
			}
		})
	}
	if got := pageMembers(t, f.get(unit), "result"); got != "" {
		t.Fatalf("a refused submission stored an inspection: %q", got)
	}
}

// The replay classes: the preconditions on the unit's state are RETRYABLE (the key is released), the refusals that are
// a function of the request and the immutable checklist are FINAL (the same key replays them).
func TestInspectionRefusalsReplayByTheirClass(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	f.post("/sites/WH1/equipment-units/RT-01/out-of-service-periods", `{"reason":"REPAIR"}`)
	const target = "/sites/WH1/equipment-units/RT-01/inspections"
	if a := f.withKey("POST", target, allOK, "insp-state"); a.status != 409 || a.slug(t) != "unit-out-of-service" {
		t.Fatalf("out of service = %d %s", a.status, a.body)
	}
	f.post("/sites/WH1/equipment-units/RT-01/returns-to-service", "")
	if a := f.withKey("POST", target, allOK, "insp-state"); a.status != 201 || a.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry of a RETRYABLE refusal = %d %v %s, want 201 executed", a.status, a.header, a.body)
	}
	bad := `{"associate_id":"A-1","template_version":1,"answers":{"horn":"OK"}}`
	f.post("/sites/WH1/equipment-units/RT-01/out-of-service-periods", `{"reason":"REPAIR"}`)
	f.post("/sites/WH1/equipment-units/RT-01/returns-to-service", "")
	first := f.withKey("POST", target, bad, "insp-final")
	second := f.withKey("POST", target, bad, "insp-final")
	if first.status != 422 || second.status != 422 || second.header.Get("Idempotency-Replayed") != "true" || string(second.body) != string(first.body) {
		t.Fatalf("FINAL refusal: %d then %d %v", first.status, second.status, second.header)
	}
}

// One key, one inspection: a retry after the unit moved on replays the stored answer and records nothing.
func TestARetriedInspectionIsRecordedOnce(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01")
	const target = "/sites/WH1/equipment-units/RT-01/inspections"
	first := f.withKey("POST", target, hornBad, "insp-1")
	f.post("/sites/WH1/equipment-units/RT-01/returns-to-service", "")
	again := f.withKey("POST", target, hornBad, "insp-1")
	if first.status != 201 || again.status != 201 || again.header.Get("Idempotency-Replayed") != "true" || string(again.body) != string(first.body) {
		t.Fatalf("first %d, retry %d %v", first.status, again.status, again.header)
	}
	if got := pageMembers(t, f.get(target), "result"); got != "FAIL" {
		t.Fatalf("inspections = %q, want one", got)
	}
	if got := f.unitStatus("RT-01"); got != "AWAITING_INSPECTION" {
		t.Fatalf("a replay changed the unit: %s", got)
	}
}

func TestInspectionsAreListedNewestFirstAndPaged(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01", "RT-02")
	for i := 0; i < 3; i++ {
		f.clock.Advance(time.Minute)
		if a := f.inspect("RT-01", allOK); a.status != 201 {
			t.Fatalf("inspect %d = %d %s", i, a.status, a.body)
		}
	}
	f.clock.Advance(time.Minute)
	f.inspect("RT-02", hornBad)
	all := f.get("/sites/WH1/equipment-units/RT-01/inspections")
	want := memory.SeqInspectionID(3).String() + "," + memory.SeqInspectionID(2).String() + "," + memory.SeqInspectionID(1).String()
	if got := pageMembers(t, all, "inspection_id"); got != want {
		t.Fatalf("list = %s, want %s", got, want)
	}
	first := f.get("/sites/WH1/equipment-units/RT-01/inspections?limit=2")
	cursor, _ := first.json(t)["nextCursor"].(string)
	if pageMembers(t, first, "inspection_id") != memory.SeqInspectionID(3).String()+","+memory.SeqInspectionID(2).String() || cursor == "" {
		t.Fatalf("first page = %s", first.body)
	}
	second := f.get("/sites/WH1/equipment-units/RT-01/inspections?limit=2&cursor=" + cursor)
	if pageMembers(t, second, "inspection_id") != memory.SeqInspectionID(1).String() || second.json(t)["nextCursor"] != nil {
		t.Fatalf("second page = %s", second.body)
	}
	if got := pageMembers(t, f.get("/sites/WH1/equipment-units/RT-02/inspections"), "result"); got != "FAIL" {
		t.Fatalf("the other unit's list = %q", got)
	}
}

func TestAnEmptyInspectionListAndItsRefusals(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(false, "RT-01")
	if a := f.get("/sites/WH1/equipment-units/RT-01/inspections"); a.status != 200 || strings.TrimSpace(string(a.body)) != `{"items":[]}` {
		t.Fatalf("no inspection = %d %s, want an empty array", a.status, a.body)
	}
	for target, want := range map[string]string{
		"/sites/WH1/equipment-units/NOPE/inspections":                  "not-found",
		"/sites/WH1/equipment-units/RT-01/inspections?limit=0":         "invalid-query",
		"/sites/WH1/equipment-units/RT-01/inspections?cursor=AAAA":     "invalid-query",
		"/sites/WH1/equipment-units/RT-01/inspections?kind=x":          "unknown-query-parameter",
		"/sites/WH1/equipment-units/-bad/inspections":                  "invalid-path-parameter",
		"/equipment-inspections/" + memory.SeqInspectionID(9).String(): "not-found",
		"/equipment-inspections/not-an-id":                             "not-found",
	} {
		if a := f.get(target); a.status < 400 || a.slug(t) != want {
			t.Errorf("GET %s = %d %s, want %s", target, a.status, a.body, want)
		}
	}
}

func TestAnInspectionIsReadByItsId(t *testing.T) {
	f := newFixture(t)
	f.reachUnits(true, "RT-01")
	rec := f.inspect("RT-01", allOK)
	got := f.get(rec.header.Get("Location"))
	m := got.json(t)
	if got.status != 200 || m["result"] != "PASS" || m["unit_id"] != memory.SeqUnitID(1).String() || m["associate_id"] != "A-1" {
		t.Fatalf("GET = %d %s", got.status, got.body)
	}
	for _, k := range []string{"unit_status", "unit_version", "valid_until", "unit_code"} {
		if _, has := m[k]; has {
			t.Errorf("the stored inspection carries %s, which is what it did to the unit and not part of the record", k)
		}
	}
}
