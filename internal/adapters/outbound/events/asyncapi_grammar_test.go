package events_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The event spec states the capability grammar in words and pins no pattern on it: the producer enforces the exact
// grammar in the domain (and the REST spec), and a pattern added to a published event schema is a break for every
// consumer that pins it. A consumer validates what it needs itself.
func TestTheAsyncAPICapabilitiesStateTheGrammarWithoutAPattern(t *testing.T) {
	spec := loadAsyncSpec(t)
	found := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if caps, ok := x["capabilities"].(map[string]any); ok {
				found++
				checkCapabilitiesSchema(t, caps)
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(spec.Components.Schemas)
	if found != 2 {
		t.Fatalf("found %d capabilities schemas, want 2: EquipmentTypeDefined and EquipmentSignedOn", found)
	}
}

func checkCapabilitiesSchema(t *testing.T, caps map[string]any) {
	t.Helper()
	items, ok := caps["items"].(map[string]any)
	if !ok || items["type"] != "string" {
		t.Fatalf("capabilities items = %v, want a string schema", caps["items"])
	}
	if _, has := items["pattern"]; has {
		t.Errorf("the capabilities items carry the pattern %v: the published schema must not pin one", items["pattern"])
	}
	for where, node := range map[string]map[string]any{"property": caps, "items": items} {
		d, _ := node["description"].(string)
		for _, want := range []string{"access:", "LIFT_HIGH", "upper-case", "hu:", "equip:", "a-z 0-9"} {
			if !strings.Contains(d, want) {
				t.Errorf("the capabilities %s description does not state the grammar (missing %q): %q", where, want, d)
			}
		}
	}
}

// Every capability the service emits satisfies the domain grammar: each golden envelope, whatever the event.
func TestEveryGoldenCapabilitySatisfiesTheDomainGrammar(t *testing.T) {
	files, err := filepath.Glob("testdata/*.golden.json")
	check(t, err)
	withCapabilities := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		check(t, err)
		data, _ := asJSONValue(t, raw).(map[string]any)["data"].(map[string]any)
		caps, present := data["capabilities"].([]any)
		if !present {
			continue
		}
		withCapabilities++
		for _, c := range caps {
			if _, err := shared.NewCapability(c.(string)); err != nil {
				t.Errorf("%s: capability %v is not in the domain grammar: %v", f, c, err)
			}
		}
	}
	if withCapabilities != 4 {
		t.Fatalf("%d goldens carry capabilities, want 4 (two type definitions, two sign-ons)", withCapabilities)
	}
}

// Every event of the scenario, raised by the real use cases and encoded, carries only capabilities of the domain
// grammar.
func TestEveryEncodedCapabilitySatisfiesTheDomainGrammar(t *testing.T) {
	s := newScenario(t)
	checked := 0
	for _, n := range s.events {
		m, err := events.Encoder{}.Encode(context.Background(), n.ev)
		check(t, err)
		data, _ := asJSONValue(t, m.Value).(map[string]any)["data"].(map[string]any)
		caps, present := data["capabilities"].([]any)
		if !present {
			continue
		}
		for _, c := range caps {
			checked++
			if _, err := shared.NewCapability(c.(string)); err != nil {
				t.Errorf("%s: capability %v is not in the domain grammar: %v", n.name, c, err)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no encoded event carried a capability")
	}
}
