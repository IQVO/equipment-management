package http_test

import (
	"strings"
	"testing"
)

func TestDefineAndReadATypeAnswersTheFullDefinition(t *testing.T) {
	f := newFixture(t)
	a := f.post("/equipment-types", jackType)
	if a.status != 201 || a.header.Get("Location") != "/equipment-types/pallet-jack" {
		t.Fatalf("define = %d %v %s", a.status, a.header, a.body)
	}
	m := a.json(t)
	limits, _ := m["limits"].(map[string]any)
	if m["code"] != "pallet-jack" || m["name"] != "Pallet jack" || m["class"] != "MOBILE_AID" || m["version"] != float64(1) || m["requires_pre_use_check"] != false ||
		limits["max_load_kg"] != float64(2000) || limits["positions"] != float64(2) {
		t.Fatalf("type body = %v", m)
	}
	// The domain adds the capability every type grants and stores the list sorted.
	assertCapabilities(t, m, "access:FLOOR", "equip:pallet-jack", "hu:pallet")
	assertAbsent(t, a.body, m, "licence_qualification", "checklist_template_id", "checklist_template_version")
	assertAbsent(t, a.body, limits, "max_lift_height_m")
	got := f.get("/equipment-types/pallet-jack")
	if got.status != 200 || string(got.body) != string(a.body) {
		t.Fatalf("get = %d %s, want the defined body %s", got.status, got.body, a.body)
	}
}

// The lift height is metres with one decimal in the API and decimetres in the domain: the conversion is exact both ways.
func TestTheLiftHeightIsMetresWithOneDecimal(t *testing.T) {
	f := newFixture(t)
	f.publishTemplate()
	a := f.post("/equipment-types", reachDef)
	if a.status != 201 {
		t.Fatalf("define the truck = %d %s", a.status, a.body)
	}
	m := a.json(t)
	limits := m["limits"].(map[string]any)
	if limits["max_lift_height_m"] != 9.5 || m["licence_qualification"] != "reach-truck" || m["requires_pre_use_check"] != true ||
		m["checklist_template_id"] != "pre-use" || m["checklist_template_version"] != float64(1) {
		t.Fatalf("truck body = %v", m)
	}
	if !strings.Contains(string(a.body), `"max_lift_height_m":9.5`) {
		t.Fatalf("the lift height is not written as 9.5: %s", a.body)
	}
	for _, c := range []struct {
		height string
		status int
		slug   string
	}{
		{"0.1", 201, ""}, {"30", 201, ""}, {"30.0", 201, ""}, {"12.3", 201, ""},
		{"0", 422, "invalid-limits"}, {"-1", 422, "invalid-limits"}, {"30.1", 422, "invalid-limits"}, {"9.55", 422, "invalid-limits"},
		{"0.05", 422, "invalid-limits"}, {"1e1", 201, ""}, {"1e-1", 201, ""}, {"1e-2", 422, "invalid-limits"}, {"99999999999999999999", 422, "invalid-limits"},
	} {
		body := `{"code":"lift-` + strings.NewReplacer(".", "-", "-", "m", "+", "p").Replace(c.height) + `","name":"Lift","class":"DEVICE","limits":{"max_lift_height_m":` + c.height + `}}`
		got := f.post("/equipment-types", body)
		if got.status != c.status || (c.slug != "" && got.slug(t) != c.slug) {
			t.Errorf("height %s = %d %s, want %d %s", c.height, got.status, got.body, c.status, c.slug)
		}
	}
}

func TestListTypesPagesByCodeAndFiltersByClass(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	f.post("/equipment-types", cartType)
	f.post("/equipment-types", `{"code":"scanner","name":"Scanner","class":"DEVICE"}`)
	all := f.get("/equipment-types")
	items := all.json(t)["items"].([]any)
	if all.status != 200 || len(items) != 3 || items[0].(map[string]any)["code"] != "pallet-jack" || items[1].(map[string]any)["code"] != "scanner" {
		t.Fatalf("list = %d %s", all.status, all.body)
	}
	if _, has := all.json(t)["nextCursor"]; has {
		t.Errorf("the last page names a next cursor: %s", all.body)
	}
	first := f.get("/equipment-types?limit=2")
	cursor, _ := first.json(t)["nextCursor"].(string)
	if len(first.json(t)["items"].([]any)) != 2 || cursor == "" {
		t.Fatalf("first page = %s", first.body)
	}
	second := f.get("/equipment-types?limit=2&cursor=" + cursor)
	rest := second.json(t)["items"].([]any)
	if len(rest) != 1 || rest[0].(map[string]any)["code"] != "tote-cart" {
		t.Fatalf("second page = %s", second.body)
	}
	devices := f.get("/equipment-types?class=DEVICE").json(t)["items"].([]any)
	if len(devices) != 2 {
		t.Fatalf("class filter = %v", devices)
	}
	if empty := f.get("/equipment-types?class=MOBILE_AID&limit=1&cursor=" + cursor); empty.status != 200 {
		t.Fatalf("a cursor past the end of a filtered list = %d %s", empty.status, empty.body)
	}
}

func TestAnEmptyListIsAnEmptyArray(t *testing.T) {
	f := newFixture(t)
	if a := f.get("/equipment-types"); a.status != 200 || string(a.body) != "{\"items\":[]}\n" {
		t.Fatalf("empty types = %d %q", a.status, a.body)
	}
	if a := f.get("/sites/NOWHERE/equipment-units"); a.status != 200 || string(a.body) != "{\"items\":[]}\n" {
		t.Fatalf("empty units = %d %q", a.status, a.body)
	}
}

func TestRedefineReplacesTheTypeWhenTheCallerReadTheCurrentVersion(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	renamed := `{"name":"Hand pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet"],"version":1}`
	a := f.put("/equipment-types/pallet-jack", renamed)
	m := a.json(t)
	if a.status != 200 || m["name"] != "Hand pallet jack" || m["version"] != float64(2) {
		t.Fatalf("redefine = %d %s", a.status, a.body)
	}
	if _, has := m["limits"]; has {
		t.Errorf("a replace that names no limits kept them: %s", a.body)
	}
	if got := f.get("/equipment-types/pallet-jack").json(t); got["name"] != "Hand pallet jack" || got["version"] != float64(2) {
		t.Fatalf("get after the redefinition = %v", got)
	}
}

func TestEveryRefusalOfTheTypeRoutes(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	f.jackUnit("PJ-01") // the type has a unit now: its class is fixed
	for _, tc := range []struct {
		name, method, target, body string
		status                     int
		slug                       string
	}{
		{"define twice", "POST", "/equipment-types", jackType, 409, "type-already-defined"},
		{"define with a bad code", "POST", "/equipment-types", `{"code":"Bad Code","name":"X","class":"DEVICE"}`, 422, "invalid-type"},
		{"define with an empty name", "POST", "/equipment-types", `{"code":"x","name":" ","class":"DEVICE"}`, 422, "invalid-type"},
		{"define with an unknown class", "POST", "/equipment-types", `{"code":"x","name":"X","class":"FORKLIFT"}`, 422, "invalid-type"},
		{"define a truck with no check or licence", "POST", "/equipment-types", `{"code":"x","name":"X","class":"POWERED_TRUCK"}`, 422, "invalid-type"},
		{"define with a bad capability", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","capabilities":["Bad:Cap"]}`, 422, "invalid-capability"},
		{"define with another type's capability", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","capabilities":["equip:other"]}`, 422, "invalid-capability"},
		{"define with too many capabilities", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","capabilities":["hu:a","hu:b","hu:c","hu:d","hu:e","hu:f","hu:g","hu:h","hu:i"]}`, 422, "invalid-capability"},
		{"define with a load over the ceiling", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","limits":{"max_load_kg":100001}}`, 422, "invalid-limits"},
		{"define with a zero load", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","limits":{"max_load_kg":0}}`, 422, "invalid-limits"},
		{"define with 65 positions", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","limits":{"positions":65}}`, 422, "invalid-limits"},
		{"define pinning a checklist nobody published", "POST", "/equipment-types", reachDef, 422, "unknown-template"},
		{"define with a bad licence name", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","licence_qualification":"` + strings.Repeat("q", 81) + `"}`, 422, "invalid-type"},
		{"define malformed JSON", "POST", "/equipment-types", `{`, 400, "malformed-request-body"},
		{"define an unknown field", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","bogus":1}`, 400, "malformed-request-body"},
		{"define a field of the wrong type", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","requires_pre_use_check":"yes"}`, 400, "malformed-request-body"},
		{"define an unknown limit", "POST", "/equipment-types", `{"code":"x","name":"X","class":"DEVICE","limits":{"weight":1}}`, 400, "malformed-request-body"},
		{"define with no body", "POST", "/equipment-types", ``, 400, "malformed-request-body"},
		{"get a type that is not defined", "GET", "/equipment-types/ghost", ``, 404, "not-found"},
		{"get a bad code", "GET", "/equipment-types/Bad_Code", ``, 400, "invalid-path-parameter"},
		{"list an unknown parameter", "GET", "/equipment-types?page=2", ``, 400, "unknown-query-parameter"},
		{"list a limit that is not a number", "GET", "/equipment-types?limit=x", ``, 400, "invalid-query-parameter"},
		{"list a repeated limit", "GET", "/equipment-types?limit=1&limit=2", ``, 400, "invalid-query-parameter"},
		{"list a limit of zero", "GET", "/equipment-types?limit=0", ``, 400, "invalid-query"},
		{"list a limit over the maximum", "GET", "/equipment-types?limit=501", ``, 400, "invalid-query"},
		{"list a cursor nobody made", "GET", "/equipment-types?cursor=garbage", ``, 400, "invalid-query"},
		{"list an unknown class", "GET", "/equipment-types?class=FORKLIFT", ``, 400, "invalid-query"},
		{"redefine a type that is not defined", "PUT", "/equipment-types/ghost", `{"name":"X","class":"DEVICE","version":1}`, 404, "not-found"},
		{"redefine from a stale version", "PUT", "/equipment-types/pallet-jack", `{"name":"Other","class":"MOBILE_AID","version":7}`, 409, "concurrent-update"},
		{"redefine to the same definition", "PUT", "/equipment-types/pallet-jack", jackBody[:len(jackBody)-1] + `,"version":1}`, 409, "no-change"},
		{"redefine the class of a type with units", "PUT", "/equipment-types/pallet-jack", `{"name":"Pallet jack","class":"DEVICE","version":1}`, 409, "type-has-units"},
		{"redefine with a bad name", "PUT", "/equipment-types/pallet-jack", `{"name":"","class":"MOBILE_AID","version":1}`, 422, "invalid-type"},
		{"redefine with no version", "PUT", "/equipment-types/pallet-jack", `{"name":"X","class":"MOBILE_AID"}`, 400, "malformed-request-body"},
		{"redefine naming the code", "PUT", "/equipment-types/pallet-jack", `{"code":"pallet-jack","name":"X","class":"MOBILE_AID","version":1}`, 400, "malformed-request-body"},
		{"redefine a bad code", "PUT", "/equipment-types/-x", `{"name":"X","class":"DEVICE","version":1}`, 400, "invalid-path-parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			var a answer
			switch tc.method {
			case "GET":
				a = f.get(tc.target)
			case "PUT":
				a = f.put(tc.target, tc.body)
			default:
				a = f.post(tc.target, tc.body)
			}
			if a.status != tc.status || a.slug(t) != tc.slug {
				t.Fatalf("%s %s = %d %s, want %d %s", tc.method, tc.target, a.status, a.body, tc.status, tc.slug)
			}
		})
	}
}

// A refusal leaves nothing behind: the failed definitions did not store a type.
func TestARefusedDefinitionStoresNothing(t *testing.T) {
	f := newFixture(t)
	f.post("/equipment-types", `{"code":"x","name":"X","class":"DEVICE","limits":{"max_load_kg":0}}`)
	f.post("/equipment-types", reachDef)
	if got := f.get("/equipment-types").json(t)["items"].([]any); len(got) != 0 {
		t.Fatalf("a refused definition left %d types", len(got))
	}
	if n := len(f.store.EventNames()); n != 0 {
		t.Fatalf("a refused definition raised %d events", n)
	}
}

func TestTypeCommandsRaiseTheirEvents(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	f.put("/equipment-types/pallet-jack", `{"name":"Hand pallet jack","class":"MOBILE_AID","version":1}`)
	if got := strings.Join(f.store.EventNames(), ","); got != "TypeDefined,TypeDefined" {
		t.Fatalf("events = %s", got)
	}
}

// assertAbsent fails for each member that is in the object: an absent value is left out, not written as null or zero.
func assertAbsent(t *testing.T, body []byte, object map[string]any, members ...string) {
	t.Helper()
	for _, name := range members {
		if _, has := object[name]; has {
			t.Errorf("an absent %s is in the body: %s", name, body)
		}
	}
}

func assertCapabilities(t *testing.T, m map[string]any, want ...string) {
	t.Helper()
	caps, _ := m["capabilities"].([]any)
	if len(caps) != len(want) {
		t.Fatalf("capabilities = %v, want %v", caps, want)
	}
	for i, w := range want {
		if caps[i] != w {
			t.Fatalf("capabilities = %v, want %v", caps, want)
		}
	}
}

// A JSON number that holds a whole value is one number however it is written: the schema type integer allows 2000,
// 2000.0 and 2e3, and every client library does not print the same one. A fraction is still refused.
func TestWholeNumbersAreAcceptedInEveryJSONSpelling(t *testing.T) {
	f := newFixture(t)
	for i, limits := range []string{`{"max_load_kg":2000.0,"positions":2.0}`, `{"max_load_kg":2e3,"positions":2E0}`} {
		code := "jack-" + itoa(i)
		a := f.post("/equipment-types", `{"code":"`+code+`","name":"Jack","class":"MOBILE_AID","limits":`+limits+`}`)
		if a.status != 201 || member(a.json(t), "limits", "max_load_kg") != float64(2000) {
			t.Errorf("limits %s = %d %s, want 201 with a load of 2000", limits, a.status, a.body)
		}
	}
	a := f.put("/equipment-types/jack-0", `{"name":"Jack","class":"MOBILE_AID","limits":{"max_load_kg":2100.0},"version":1.0}`)
	if a.status != 200 || a.json(t)["version"] != float64(2) {
		t.Errorf("a version written 1.0 = %d %s, want 200 at version 2", a.status, a.body)
	}
	for _, body := range []string{
		`{"code":"cart","name":"Cart","class":"MOBILE_AID","limits":{"max_load_kg":2000.5}}`,
		`{"code":"cart","name":"Cart","class":"MOBILE_AID","limits":{"positions":"2"}}`,
		`{"code":"cart","name":"Cart","class":"MOBILE_AID","limits":{"positions":1e400}}`,
	} {
		if a := f.post("/equipment-types", body); a.status != 400 || a.slug(t) != "malformed-request-body" {
			t.Errorf("%s = %d %.100s, want 400 malformed-request-body", body, a.status, a.body)
		}
	}
}

// member reads a nested member of a decoded object.
func member(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[p]
	}
	return cur
}

// A checklist version no table could hold is a version nobody published: unknown-template, not a server error.
func TestAChecklistVersionBeyondAnyPublishedOneIsUnknownNotAServerError(t *testing.T) {
	f := newFixture(t)
	a := f.post("/equipment-types", `{"code":"cart","name":"Cart","class":"MOBILE_AID","requires_pre_use_check":true,"checklist_template_id":"pre-use","checklist_template_version":13126024333}`)
	if a.status != 422 || a.slug(t) != "unknown-template" {
		t.Fatalf("define = %d %.120s, want 422 unknown-template", a.status, a.body)
	}
}

// An access class is written upper case, as the vocabulary owner publishes it; the old slug spelling is refused.
func TestTheAccessClassOfAGrantIsUpperCase(t *testing.T) {
	f := newFixture(t)
	slug := strings.Replace(jackType, "access:FLOOR", "access:floor", 1)
	if a := f.post("/equipment-types", slug); a.status != 422 || !strings.Contains(string(a.body), "invalid-capability") {
		t.Fatalf("define with access:floor = %d %s, want 422 invalid-capability", a.status, a.body)
	}
	if a := f.post("/equipment-types", jackType); a.status != 201 {
		t.Fatalf("define with access:FLOOR = %d %s", a.status, a.body)
	}
}
