package mcp_test

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var update = flag.Bool("update", false, "rewrite the MCP tool registry golden file")

// The six reads of this context's MCP charter (ADR 0014): no sign-on, no inspection, no defect report, nothing that
// writes. The set is pinned here and, with every schema, in testdata/tool_registry.golden.json.
var wantTools = []string{
	"get_checklist_template", "get_equipment_session", "get_equipment_unit", "get_site_equipment_policy",
	"list_active_equipment_sessions", "list_equipment_units",
}

var verbNoun = regexp.MustCompile(`^(get|list)_[a-z]+(_[a-z]+)*$`)

func listTools(t *testing.T) []*sdk.Tool {
	t.Helper()
	s, _ := session(t)
	listed, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(listed.Tools, func(i, j int) bool { return listed.Tools[i].Name < listed.Tools[j].Name })
	return listed.Tools
}

func TestTheSurfaceIsReadOnlyAtAuthorityL1(t *testing.T) {
	tools := listTools(t)
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || !a.IdempotentHint || a.OpenWorldHint == nil || *a.OpenWorldHint || (a.DestructiveHint != nil && *a.DestructiveHint) ||
			tool.Meta["com.warehouse/authority"] != "L1" || len(tool.Description) < 80 || !verbNoun.MatchString(tool.Name) {
			t.Errorf("tool %s = %+v meta %v", tool.Name, a, tool.Meta)
		}
	}
	if strings.Join(names, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("tools = %v, want exactly %v", names, wantTools)
	}
}

// Every tool declares an input and an output schema; identifiers are opaque (ids, codes), the unit status is a closed
// enum from the domain, and no property can carry a person's name, contact data or free text of an operator.
func TestSchemasCarryClosedEnumsAndNoPersonalFields(t *testing.T) {
	personal := regexp.MustCompile(`(?i)^(.*_)?(name|email|phone|mobile|address|contact|notes?|comments?|photo)$`)
	for _, tool := range listTools(t) {
		if tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Errorf("%s publishes no input or output schema", tool.Name)
		}
		for _, schema := range []any{tool.InputSchema, tool.OutputSchema} {
			b, _ := json.Marshal(schema)
			var tree any
			_ = json.Unmarshal(b, &tree)
			walkProperties(tree, func(prop string) {
				if personal.MatchString(prop) {
					t.Errorf("%s: property %q looks like personal data", tool.Name, prop)
				}
			})
		}
	}
	for _, tool := range listTools(t) {
		if tool.Name != "list_equipment_units" {
			continue
		}
		b, _ := json.Marshal(tool.InputSchema)
		var in struct {
			Properties map[string]struct {
				Enum []string `json:"enum"`
			} `json:"properties"`
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(b, &in); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(in.Properties["status"].Enum, ","); got != "AVAILABLE,IN_USE,AWAITING_INSPECTION,OUT_OF_SERVICE,CHARGING" {
			t.Errorf("the status enum = %q, want the five unit statuses of the domain", got)
		}
		if strings.Join(in.Required, ",") != "site" {
			t.Errorf("list_equipment_units requires %v, want only site", in.Required)
		}
	}
}

func walkProperties(node any, visit func(string)) {
	switch n := node.(type) {
	case map[string]any:
		if props, ok := n["properties"].(map[string]any); ok {
			for name := range props {
				visit(name)
			}
		}
		for _, v := range n {
			walkProperties(v, visit)
		}
	case []any:
		for _, v := range n {
			walkProperties(v, visit)
		}
	}
}

// The one resource is scoped to a site's policy, not a dump of the context; the one prompt is the operator procedure.
func TestTheSurfaceOffersOneResourceAndOnePrompt(t *testing.T) {
	s, _ := session(t)
	rt, err := s.ListResourceTemplates(context.Background(), nil)
	if err != nil || len(rt.ResourceTemplates) != 1 || rt.ResourceTemplates[0].URITemplate != "warehouse://equipment-management/sites/{site}/policy" {
		t.Fatalf("resource templates = %+v %v", rt, err)
	}
	res, err := s.ReadResource(context.Background(), &sdk.ReadResourceParams{URI: "warehouse://equipment-management/sites/WH1/policy"})
	if err != nil || !strings.Contains(res.Contents[0].Text, `"pre_use_gate":true`) || !strings.Contains(res.Contents[0].Text, `"site":"WH1"`) {
		t.Fatalf("read resource = %+v %v", res, err)
	}
	ps, err := s.ListPrompts(context.Background(), nil)
	if err != nil || len(ps.Prompts) != 1 || ps.Prompts[0].Name != "explain_sign_on_refusal" {
		t.Fatalf("prompts = %+v %v", ps, err)
	}
	p, err := s.GetPrompt(context.Background(), &sdk.GetPromptParams{Name: "explain_sign_on_refusal", Arguments: map[string]string{"site": "WH1", "unit_code": "RT-02"}})
	text := ""
	if err == nil {
		text = p.Messages[0].Content.(*sdk.TextContent).Text
	}
	for _, want := range []string{"get_equipment_unit(site = WH1, unit_code = RT-02)", "get_site_equipment_policy(site = WH1)", "list_active_equipment_sessions(site = WH1)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("prompt = %v %q, want %q", err, text, want)
		}
	}
}

// TestToolRegistryGolden pins every tool, schema, annotation and authority: go test ./internal/adapters/inbound/mcp -run TestToolRegistryGolden -update
func TestToolRegistryGolden(t *testing.T) {
	got, err := json.MarshalIndent(listTools(t), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "tool_registry.golden.json")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to create it): %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("the MCP tool registry drifted from %s; review the change and re-run with -update.\ngot:\n%s", path, got)
	}
}
