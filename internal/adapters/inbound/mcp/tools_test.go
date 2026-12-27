package mcp_test

import (
	"context"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func items(t *testing.T, out map[string]any) []map[string]any {
	t.Helper()
	raw, ok := out["items"].([]any)
	if !ok {
		t.Fatalf("no items list in %v", out)
	}
	res := make([]map[string]any, len(raw))
	for i, r := range raw {
		res[i] = r.(map[string]any)
	}
	return res
}

func unitCodes(units []map[string]any) []string {
	out := make([]string, len(units))
	for i, u := range units {
		out[i], _ = u["unit_code"].(string)
	}
	return out
}

func TestEveryUnitToolReadsTheUseCases(t *testing.T) {
	s, _ := session(t)
	all, isErr := call(t, s, "list_equipment_units", map[string]any{"site": siteWH1})
	if isErr || strings.Join(unitCodes(items(t, all)), ",") != "CT-01,RT-01,RT-02" {
		t.Fatalf("list_equipment_units = %v", all)
	}
	oos, isErr := call(t, s, "list_equipment_units", map[string]any{"site": siteWH1, "status": "OUT_OF_SERVICE"})
	got := items(t, oos)
	if isErr || len(got) != 1 || got[0]["unit_code"] != "CT-01" || got[0]["status"] != "OUT_OF_SERVICE" {
		t.Fatalf("OUT_OF_SERVICE units = %v", oos)
	}
	reason := got[0]["out_of_service"].(map[string]any)
	if reason["reason"] != "REPAIR" || reason["since"] == nil {
		t.Fatalf("out_of_service = %v", reason)
	}
	trucks, _ := call(t, s, "list_equipment_units", map[string]any{"site": siteWH1, "type_code": "reach-truck"})
	if strings.Join(unitCodes(items(t, trucks)), ",") != "RT-01,RT-02" {
		t.Fatalf("units of the type reach-truck = %v", trucks)
	}
	empty, isErr := call(t, s, "list_equipment_units", map[string]any{"site": "NOWHERE"})
	if isErr || len(items(t, empty)) != 0 {
		t.Fatalf("a site with no units = %v, want an empty list (sites are not registered here)", empty)
	}
}

func TestGetEquipmentUnitAnswersStatusTypeReasonAndInspectionDue(t *testing.T) {
	s, _ := session(t)
	rt, isErr := call(t, s, "get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "RT-01"})
	if isErr || rt["status"] != "AVAILABLE" || rt["type_code"] != "reach-truck" || rt["site"] != siteWH1 ||
		rt["last_pass_at"] == nil || rt["inspection_valid_until"] != "2026-12-22T16:00:00Z" {
		t.Fatalf("get_equipment_unit RT-01 = %v", rt)
	}
	if _, has := rt["out_of_service"]; has {
		t.Fatalf("an available unit has no out_of_service: %v", rt)
	}
	ct, _ := call(t, s, "get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "CT-01"})
	if ct["status"] != "OUT_OF_SERVICE" || ct["out_of_service"].(map[string]any)["reason"] != "REPAIR" {
		t.Fatalf("get_equipment_unit CT-01 = %v", ct)
	}
	if _, has := ct["inspection_valid_until"]; has {
		t.Fatalf("a unit out of service holds no pass: %v", ct)
	}
}

func TestSessionToolsReadTheUseCasesAndCarryOnlyOpaqueIds(t *testing.T) {
	s, id := session(t)
	active, isErr := call(t, s, "list_active_equipment_sessions", map[string]any{"site": siteWH1})
	got := items(t, active)
	if isErr || len(got) != 1 || got[0]["session_id"] != id || got[0]["status"] != "ACTIVE" || got[0]["associate_id"] != "A-1" ||
		got[0]["station_id"] != "ST-7" || got[0]["unit_code"] != "RT-02" {
		t.Fatalf("list_active_equipment_sessions = %v", active)
	}
	one, isErr := call(t, s, "get_equipment_session", map[string]any{"session_id": id})
	if isErr || one["session_id"] != id || one["type_code"] != "reach-truck" {
		t.Fatalf("get_equipment_session = %v", one)
	}
	assertGrantsAndLimits(t, one)
}

func assertGrantsAndLimits(t *testing.T, one map[string]any) {
	t.Helper()
	caps := one["capabilities"].([]any)
	if len(caps) != 3 || caps[0] != "access:LIFT_HIGH" || caps[1] != "equip:reach-truck" || caps[2] != "hu:pallet" {
		t.Fatalf("capabilities = %v, want the three grants sorted", caps)
	}
	if lim := one["limits"].(map[string]any); lim["max_load_kg"] != 1600.0 || lim["positions"] != 1.0 {
		t.Fatalf("limits = %v", one["limits"])
	}
	if _, has := one["ended_at"]; has {
		t.Fatalf("an active session has not ended: %v", one)
	}
}

func TestPolicyAndTemplateToolsReadTheUseCases(t *testing.T) {
	s, _ := session(t)
	p, isErr := call(t, s, "get_site_equipment_policy", map[string]any{"site": siteWH1})
	if isErr || p["pre_use_gate"] != true || p["licence_check"] != false || p["inspection_validity_hours"] != 8.0 || p["session_max_hours"] != 12.0 || p["version"] != 1.0 {
		t.Fatalf("get_site_equipment_policy = %v", p)
	}
	d, _ := call(t, s, "get_site_equipment_policy", map[string]any{"site": "OTHER"})
	if d["version"] != 0.0 || d["pre_use_gate"] != false || d["inspection_validity_hours"] != 8.0 {
		t.Fatalf("the policy of a site that stored none = %v, want the default at version 0", d)
	}
	tpl, isErr := call(t, s, "get_checklist_template", map[string]any{"template_id": "pre-use", "version": 1})
	if isErr || tpl["title"] != "Pre-use check" || tpl["version"] != 1.0 {
		t.Fatalf("get_checklist_template = %v", tpl)
	}
	assertTemplateItems(t, tpl["items"].([]any))
}

func assertTemplateItems(t *testing.T, its []any) {
	t.Helper()
	if len(its) != 2 || its[0].(map[string]any)["item_code"] != "horn" || its[1].(map[string]any)["allow_not_applicable"] != true {
		t.Fatalf("items = %v", its)
	}
}

func TestAListPagesWithAnOpaqueCursor(t *testing.T) {
	s, _ := session(t)
	first, _ := call(t, s, "list_equipment_units", map[string]any{"site": siteWH1, "limit": 2})
	cursor, _ := first["next_cursor"].(string)
	if len(items(t, first)) != 2 || cursor == "" {
		t.Fatalf("first page = %v", first)
	}
	second, _ := call(t, s, "list_equipment_units", map[string]any{"site": siteWH1, "limit": 2, "cursor": cursor})
	if got := unitCodes(items(t, second)); strings.Join(got, ",") != "RT-02" || second["next_cursor"] != nil {
		t.Fatalf("second page = %v", second)
	}
}

func TestEveryRefusalIsTheRESTSlug(t *testing.T) {
	s, _ := session(t)
	for _, c := range []struct {
		tool string
		args map[string]any
		slug string
	}{
		{"get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "RT-99"}, "not-found"},
		{"get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "bad code!"}, "invalid-unit"},
		{"get_equipment_unit", map[string]any{"site": "  ", "unit_code": "RT-01"}, "invalid-unit"},
		{"get_equipment_session", map[string]any{"session_id": "0198a2f1-7c1e-7b2a-9c3d-123456789abc"}, "not-found"},
		{"get_equipment_session", map[string]any{"session_id": "not-a-uuid"}, "not-found"},
		{"get_checklist_template", map[string]any{"template_id": "pre-use", "version": 9}, "not-found"},
		{"get_checklist_template", map[string]any{"template_id": "No Such", "version": 1}, "invalid-template"},
		{"get_checklist_template", map[string]any{"template_id": "pre-use", "version": 0}, "invalid-query"},
		{"get_site_equipment_policy", map[string]any{"site": "  "}, "invalid-unit"},
		{"list_equipment_units", map[string]any{"site": siteWH1, "limit": 501}, "invalid-query"},
		{"list_equipment_units", map[string]any{"site": siteWH1, "cursor": "garbage"}, "invalid-query"},
		{"list_active_equipment_sessions", map[string]any{"site": siteWH1, "cursor": "garbage"}, "invalid-query"},
		{"list_equipment_units", map[string]any{"site": siteWH1, "type_code": "Bad Type"}, "invalid-type"},
	} {
		if e, isErr := call(t, s, c.tool, c.args); !isErr || !strings.HasPrefix(e["error"].(string), c.slug+":") {
			t.Errorf("%s %v = %v, want the slug %s", c.tool, c.args, e, c.slug)
		}
	}
}

// Model input is untrusted: an unknown enum value is refused (by the published schema, then by the use case), never
// defaulted, and an argument the tool does not declare is refused too.
func TestAnUnknownEnumValueOrArgumentIsRefused(t *testing.T) {
	s, _ := session(t)
	for _, args := range []map[string]any{
		{"site": siteWH1, "status": "FLYING"},
		{"site": siteWH1, "status": "in_use"},
		{"site": siteWH1, "status": ""},
		{"site": siteWH1, "nonsense": true},
	} {
		res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "list_equipment_units", Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("list_equipment_units %v was accepted: %+v", args, res.StructuredContent)
		}
	}
	if res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "get_equipment_unit", Arguments: map[string]any{"site": siteWH1}}); err == nil && !res.IsError {
		t.Errorf("get_equipment_unit without its unit_code was accepted: %+v", res.StructuredContent)
	}
}
