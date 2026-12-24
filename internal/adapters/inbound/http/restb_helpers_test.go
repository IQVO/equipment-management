package http_test

import (
	"fmt"
	"strings"
	"testing"
)

// The checklist the routes of templates, inspections and sessions share: two required items, one of which may be not
// applicable, and an optional one.
const checklistBody = `{"title":"Pre-use check","items":[` +
	`{"item_code":"horn","text":"The horn sounds","required":true},` +
	`{"item_code":"brakes","text":"The brakes hold","required":true,"allow_not_applicable":true},` +
	`{"item_code":"mirror","text":"The mirror is clean","allow_not_applicable":true}]}`

const (
	allOK   = `{"associate_id":"A-1","template_version":1,"answers":{"horn":"OK","brakes":"OK","mirror":"OK"}}`
	hornBad = `{"associate_id":"A-1","template_version":1,"answers":{"horn":"DEFECT","brakes":"OK"}}`
)

func templatePath(id string, version int) string {
	return fmt.Sprintf("/equipment-checklist-templates/%s/versions/%d", id, version)
}

func (f *fixture) publishChecklist(version int) answer {
	f.t.Helper()
	return f.put(templatePath("pre-use", version), checklistBody)
}

// policyBody is a full policy replacement; version is the one the caller read.
func policyBody(licence, gate bool, validity, cap int, version int) string {
	return fmt.Sprintf(`{"licence_check":%t,"pre_use_gate":%t,"inspection_validity_hours":%d,"session_max_hours":%d,"version":%d}`, licence, gate, validity, cap, version)
}

// reachUnits publishes the checklist over the route, defines the reach truck that pins it and registers the units at
// WH1. With the gate on (the policy is set before the units are registered) a unit starts AWAITING_INSPECTION, with it
// off AVAILABLE.
func (f *fixture) reachUnits(gate bool, codes ...string) {
	f.t.Helper()
	if a := f.publishChecklist(1); a.status != 201 {
		f.t.Fatalf("publish the checklist: %d %s", a.status, a.body)
	}
	if a := f.post("/equipment-types", reachDef); a.status != 201 {
		f.t.Fatalf("define the reach truck: %d %s", a.status, a.body)
	}
	if gate {
		if a := f.put("/sites/WH1/equipment-policy", policyBody(false, true, 8, 12, 0)); a.status != 200 {
			f.t.Fatalf("gate on: %d %s", a.status, a.body)
		}
	}
	for _, c := range codes {
		if a := f.post("/sites/WH1/equipment-units", `{"unit_code":"`+c+`","type_code":"reach-truck"}`); a.status != 201 {
			f.t.Fatalf("register %s: %d %s", c, a.status, a.body)
		}
	}
}

func (f *fixture) inspect(unit, body string) answer {
	f.t.Helper()
	return f.post("/sites/WH1/equipment-units/"+unit+"/inspections", body)
}

func (f *fixture) signOn(unit, associate string) answer {
	f.t.Helper()
	return f.post("/sites/WH1/equipment-units/"+unit+"/sessions", `{"associate_id":"`+associate+`"}`)
}

// unitStatus is the status of the unit at WH1.
func (f *fixture) unitStatus(unit string) string {
	f.t.Helper()
	a := f.get("/sites/WH1/equipment-units/" + unit)
	s, _ := a.json(f.t)["status"].(string)
	return s
}

// ids lists one string member of every item of a page.
func pageMembers(t *testing.T, a answer, member string) string {
	t.Helper()
	if a.status != 200 {
		t.Fatalf("page = %d %s", a.status, a.body)
	}
	var out []string
	for _, it := range a.json(t)["items"].([]any) {
		out = append(out, fmt.Sprint(it.(map[string]any)[member]))
	}
	return strings.Join(out, ",")
}

// wantMembers fails for every member of m that is not the wanted value.
func wantMembers(t *testing.T, m map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}
}

// wantAbsent fails for every named member that m carries.
func wantAbsent(t *testing.T, m map[string]any, names ...string) {
	t.Helper()
	for _, k := range names {
		if _, has := m[k]; has {
			t.Errorf("the body carries %s: %v", k, m)
		}
	}
}
