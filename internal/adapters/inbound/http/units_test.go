package http_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func TestRegisterAndReadAUnit(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	a := f.registerJack("WH1", "PJ-01")
	m := a.json(t)
	if a.status != 201 || a.header.Get("Location") != "/sites/WH1/equipment-units/PJ-01" {
		t.Fatalf("register = %d %v %s", a.status, a.header, a.body)
	}
	if m["unit_id"] != memory.SeqUnitID(1).String() || m["site"] != "WH1" || m["unit_code"] != "PJ-01" || m["type_code"] != "pallet-jack" || m["status"] != "AVAILABLE" || m["version"] != float64(1) {
		t.Fatalf("unit body = %v", m)
	}
	assertAbsent(t, a.body, m, "out_of_service", "last_pass_at", "inspection_valid_until")
	if got := f.get("/sites/WH1/equipment-units/PJ-01"); got.status != 200 || string(got.body) != string(a.body) {
		t.Fatalf("get = %d %s, want %s", got.status, got.body, a.body)
	}
	if got := f.get("/sites/WH2/equipment-units/PJ-01"); got.status != 404 || got.slug(t) != "not-found" {
		t.Fatalf("the same code at another site = %d %s", got.status, got.body)
	}
	if got := strings.Join(f.store.EventNames(), ","); got != "TypeDefined,UnitRegistered" {
		t.Fatalf("events = %s", got)
	}
}

// The same unit code is a different unit at another site (a code is unique per site).
func TestAUnitCodeIsUniquePerSite(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	if a := f.registerJack("WH1", "PJ-01"); a.status != 201 {
		t.Fatal(a.body)
	}
	if a := f.registerJack("WH2", "PJ-01"); a.status != 201 {
		t.Fatalf("the same code at another site = %d %s", a.status, a.body)
	}
	if a := f.registerJack("WH1", "PJ-01"); a.status != 409 || a.slug(t) != "unit-already-registered" {
		t.Fatalf("the same code at the same site = %d %s", a.status, a.body)
	}
}

func TestListUnitsFiltersByTypeAndStatusAndPages(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	f.post("/equipment-types", cartType)
	for _, c := range []string{"PJ-01", "PJ-02", "PJ-03"} {
		f.registerJack("WH1", c)
	}
	f.post("/sites/WH1/equipment-units", `{"unit_code":"TC-01","type_code":"tote-cart"}`)
	f.registerJack("WH2", "PJ-09")
	f.post("/sites/WH1/equipment-units/PJ-02/out-of-service-periods", `{"reason":"REPAIR"}`)
	codes := func(target string) []string {
		a := f.get(target)
		if a.status != 200 {
			t.Fatalf("%s = %d %s", target, a.status, a.body)
		}
		var out []string
		for _, it := range a.json(t)["items"].([]any) {
			out = append(out, it.(map[string]any)["unit_code"].(string))
		}
		return out
	}
	for target, want := range map[string]string{
		"/sites/WH1/equipment-units":                                   "PJ-01,PJ-02,PJ-03,TC-01",
		"/sites/WH2/equipment-units":                                   "PJ-09",
		"/sites/WH1/equipment-units?type=tote-cart":                    "TC-01",
		"/sites/WH1/equipment-units?status=OUT_OF_SERVICE":             "PJ-02",
		"/sites/WH1/equipment-units?status=AVAILABLE&type=pallet-jack": "PJ-01,PJ-03",
		"/sites/WH1/equipment-units?limit=2":                           "PJ-01,PJ-02",
	} {
		if got := strings.Join(codes(target), ","); got != want {
			t.Errorf("%s = %s, want %s", target, got, want)
		}
	}
	first := f.get("/sites/WH1/equipment-units?limit=3")
	cursor := first.json(t)["nextCursor"].(string)
	if got := strings.Join(codes("/sites/WH1/equipment-units?limit=3&cursor="+cursor), ","); got != "TC-01" {
		t.Errorf("second page = %s", got)
	}
}

func TestEveryRefusalOfTheUnitRoutes(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	for _, tc := range []struct {
		name, method, target, body string
		status                     int
		slug                       string
	}{
		{"register a unit of a type that is not defined", "POST", "/sites/WH1/equipment-units", `{"unit_code":"X-1","type_code":"ghost"}`, 404, "type-not-found"},
		{"register twice", "POST", "/sites/WH1/equipment-units", `{"unit_code":"PJ-01","type_code":"pallet-jack"}`, 409, "unit-already-registered"},
		{"register a bad unit code", "POST", "/sites/WH1/equipment-units", `{"unit_code":"-bad","type_code":"pallet-jack"}`, 422, "invalid-unit"},
		{"register a unit code of 33 characters", "POST", "/sites/WH1/equipment-units", `{"unit_code":"` + strings.Repeat("A", 33) + `","type_code":"pallet-jack"}`, 422, "invalid-unit"},
		{"register an empty unit code", "POST", "/sites/WH1/equipment-units", `{"unit_code":"","type_code":"pallet-jack"}`, 422, "invalid-unit"},
		{"register a bad type code", "POST", "/sites/WH1/equipment-units", `{"unit_code":"X-1","type_code":"Bad Type"}`, 422, "invalid-type"},
		{"register naming the site in the body", "POST", "/sites/WH1/equipment-units", `{"unit_code":"X-1","type_code":"pallet-jack","site":"WH1"}`, 400, "malformed-request-body"},
		{"register in a bad site", "POST", "/sites/%20WH1/equipment-units", `{"unit_code":"X-1","type_code":"pallet-jack"}`, 400, "invalid-path-parameter"},
		{"get a unit that is not registered", "GET", "/sites/WH1/equipment-units/NOPE", ``, 404, "not-found"},
		{"get a bad unit code", "GET", "/sites/WH1/equipment-units/-bad", ``, 400, "invalid-path-parameter"},
		{"list a bad site", "GET", "/sites/WH%0A1/equipment-units", ``, 400, "invalid-path-parameter"},
		{"list an unknown parameter", "GET", "/sites/WH1/equipment-units?kind=x", ``, 400, "unknown-query-parameter"},
		{"list a bad status", "GET", "/sites/WH1/equipment-units?status=BROKEN", ``, 400, "invalid-query"},
		{"list a bad type code", "GET", "/sites/WH1/equipment-units?type=Bad%20Type", ``, 400, "invalid-query-parameter"},
		{"list a limit of zero", "GET", "/sites/WH1/equipment-units?limit=0", ``, 400, "invalid-query"},
		{"list a cursor nobody made", "GET", "/sites/WH1/equipment-units?cursor=AAAA", ``, 400, "invalid-query"},
		{"take a missing unit out of service", "POST", "/sites/WH1/equipment-units/NOPE/out-of-service-periods", `{"reason":"REPAIR"}`, 404, "not-found"},
		{"take out of service for a reason nobody knows", "POST", "/sites/WH1/equipment-units/PJ-01/out-of-service-periods", `{"reason":"CLEANING"}`, 422, "unknown-out-of-service-reason"},
		{"take out of service for a reason the system sets", "POST", "/sites/WH1/equipment-units/PJ-01/out-of-service-periods", `{"reason":"DEFECT_REPORTED"}`, 422, "unknown-out-of-service-reason"},
		{"take out of service with no reason", "POST", "/sites/WH1/equipment-units/PJ-01/out-of-service-periods", `{}`, 422, "unknown-out-of-service-reason"},
		{"take out of service with a free-text note", "POST", "/sites/WH1/equipment-units/PJ-01/out-of-service-periods", `{"reason":"REPAIR","note":"x"}`, 400, "malformed-request-body"},
		{"return a unit that is in service", "POST", "/sites/WH1/equipment-units/PJ-01/returns-to-service", ``, 409, "not-out-of-service"},
		{"return a missing unit", "POST", "/sites/WH1/equipment-units/NOPE/returns-to-service", ``, 404, "not-found"},
		{"report a defect on a unit that is not in use", "POST", "/sites/WH1/equipment-units/PJ-01/defect-reports", ``, 409, "illegal-transition"},
		{"report a defect on a missing unit", "POST", "/sites/WH1/equipment-units/NOPE/defect-reports", ``, 404, "not-found"},
		{"end charging a unit that is not charging", "POST", "/sites/WH1/equipment-units/PJ-01/charging-ends", ``, 409, "illegal-transition"},
		{"start charging a missing unit", "POST", "/sites/WH1/equipment-units/NOPE/charging-starts", ``, 404, "not-found"},
		{"a command that takes no body is sent one", "POST", "/sites/WH1/equipment-units/PJ-01/charging-starts", `{"x":1}`, 400, "malformed-request-body"},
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
}

func TestTheAvailabilityCommandsWalkTheStatusMachine(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	const base = "/sites/WH1/equipment-units/PJ-01/"
	step := func(name, path, body, status string, version float64) map[string]any {
		t.Helper()
		f.clock.Advance(time.Minute)
		a := f.post(base+path, body)
		m := a.json(t)
		if a.status != 200 || m["status"] != status || m["version"] != version {
			t.Fatalf("%s = %d %s, want status %s version %v", name, a.status, a.body, status, version)
		}
		return m
	}
	step("start charging", "charging-starts", "", "CHARGING", 2)
	if a := f.post(base+"charging-starts", ""); a.status != 409 || a.slug(t) != "illegal-transition" {
		t.Fatalf("charge a charging unit = %d %s", a.status, a.body)
	}
	step("end charging", "charging-ends", "", "AVAILABLE", 3)
	oos := step("take out of service", "out-of-service-periods", `{"reason":"MAINTENANCE"}`, "OUT_OF_SERVICE", 4)
	reason := oos["out_of_service"].(map[string]any)
	if reason["reason"] != "MAINTENANCE" || reason["since"] != "2026-12-20T12:03:00Z" {
		t.Fatalf("out_of_service = %v", reason)
	}
	if a := f.post(base+"out-of-service-periods", `{"reason":"REPAIR"}`); a.status != 409 || a.slug(t) != "already-out-of-service" {
		t.Fatalf("take a unit out of service twice = %d %s", a.status, a.body)
	}
	back := step("return to service", "returns-to-service", "", "AVAILABLE", 5)
	if _, has := back["out_of_service"]; has {
		t.Fatalf("a unit back in service still names a reason: %v", back)
	}
	if got := strings.Join(f.store.EventNames(), ","); got != "TypeDefined,UnitRegistered,AvailabilityChanged,AvailabilityChanged,AvailabilityChanged,AvailabilityChanged" {
		t.Fatalf("events = %s", got)
	}
}

// A defect report on a unit in use ends its session in the same unit of work: the session events come first.
func TestADefectReportOnAUnitInUseEndsTheSession(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	if _, err := f.svc.SignOn(context.Background(), usecases.SignOnInput{Site: "WH1", UnitCode: "PJ-01", AssociateID: "A-1"}); err != nil {
		t.Fatal(err)
	}
	if got := f.get("/sites/WH1/equipment-units/PJ-01").json(t)["status"]; got != "IN_USE" {
		t.Fatalf("status before the report = %v", got)
	}
	a := f.post("/sites/WH1/equipment-units/PJ-01/defect-reports", "")
	m := a.json(t)
	if a.status != 200 || m["status"] != "OUT_OF_SERVICE" || m["out_of_service"].(map[string]any)["reason"] != "DEFECT_REPORTED" {
		t.Fatalf("defect report = %d %s", a.status, a.body)
	}
	names := f.store.EventNames()
	if len(names) < 3 || names[len(names)-2] != "SignedOff" || names[len(names)-1] != "AvailabilityChanged" {
		t.Fatalf("events = %v, want the sign-off before the availability change", names)
	}
	if again := f.post("/sites/WH1/equipment-units/PJ-01/defect-reports", ""); again.status != 409 || again.slug(t) != "illegal-transition" {
		t.Fatalf("a second defect report = %d %s", again.status, again.body)
	}
}

// Taking a unit in use out of service goes through its session too.
func TestTakingAUnitInUseOutOfServiceEndsTheSession(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	if _, err := f.svc.SignOn(context.Background(), usecases.SignOnInput{Site: "WH1", UnitCode: "PJ-01", AssociateID: "A-1"}); err != nil {
		t.Fatal(err)
	}
	a := f.post("/sites/WH1/equipment-units/PJ-01/out-of-service-periods", `{"reason":"DAMAGE"}`)
	if a.status != 200 || a.json(t)["status"] != "OUT_OF_SERVICE" {
		t.Fatalf("out of service = %d %s", a.status, a.body)
	}
}

// A filter that is named has a value: `?type=` is not "no filter" (the schema says a type code has at least one
// character), it is a refusal, the same for every filter of every list. A cursor, which is only a position, may be empty.
func TestAFilterWithoutAValueIsRefusedNotIgnored(t *testing.T) {
	f := newFixture(t)
	for _, target := range []string{
		"/equipment-types?class=", "/sites/WH1/equipment-units?type=", "/sites/WH1/equipment-units?status=",
	} {
		if a := f.get(target); a.status != 400 || a.slug(t) != "invalid-query-parameter" {
			t.Errorf("GET %s = %d %.100s, want 400 invalid-query-parameter", target, a.status, a.body)
		}
	}
	for _, target := range []string{"/equipment-types?cursor=", "/sites/WH1/equipment-units?cursor="} {
		if a := f.get(target); a.status != 200 {
			t.Errorf("GET %s = %d %.100s, want 200 (an empty cursor is the first page)", target, a.status, a.body)
		}
	}
}
