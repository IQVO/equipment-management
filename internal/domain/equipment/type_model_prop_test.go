package equipment_test

import (
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// candidate is one definition the redefine command may be given, labelled with what the reference expects:
// group is its meaning (two candidates in a group define the same type once normalised), wantErr the refusal
// a definition that is invalid on its own gets.
type candidate struct {
	label   string
	def     equipment.TypeDefinition
	group   int
	wantErr error
}

func aidWith(mutate func(*equipment.TypeDefinition)) equipment.TypeDefinition {
	d := aidDef()
	mutate(&d)
	return d
}

func candidates() []candidate {
	return []candidate{
		{"aid", aidDef(), 0, nil},
		{"aid, grants reordered and repeated", aidWith(func(d *equipment.TypeDefinition) {
			d.Capabilities = []shared.Capability{"hu:pallet", "access:STEP", "hu:pallet"}
		}), 1, nil},
		{"aid, grants in another order", aidWith(func(d *equipment.TypeDefinition) {
			d.Capabilities = []shared.Capability{"access:STEP", "hu:pallet", "equip:order-picker-cart"}
		}), 1, nil},
		{"aid, other name", aidWith(func(d *equipment.TypeDefinition) { d.Name = "Cart" }), 2, nil},
		{"aid, name with spaces around it", aidWith(func(d *equipment.TypeDefinition) { d.Name = "  Cart " }), 2, nil},
		{"aid, limits", aidWith(func(d *equipment.TypeDefinition) { d.Limits = equipment.Limits{MaxLoadKg: 300} }), 3, nil},
		{"aid, licence", aidWith(func(d *equipment.TypeDefinition) { d.Licence = "cart-licence" }), 4, nil},
		{"aid, checked", aidWith(func(d *equipment.TypeDefinition) {
			d.RequiresPreUseCheck, d.Checklist = true, equipment.Checklist{TemplateID: "cart-check", Version: 1}
		}), 5, nil},
		{"aid, checklist version 2", aidWith(func(d *equipment.TypeDefinition) {
			d.RequiresPreUseCheck, d.Checklist = true, equipment.Checklist{TemplateID: "cart-check", Version: 2}
		}), 6, nil},
		{"device", aidWith(func(d *equipment.TypeDefinition) { d.Class = equipment.ClassDevice }), 7, nil},
		{"powered truck", aidWith(func(d *equipment.TypeDefinition) {
			d.Class, d.Licence, d.RequiresPreUseCheck = equipment.ClassPoweredTruck, "truck", true
			d.Checklist = equipment.Checklist{TemplateID: "truck-check", Version: 1}
		}), 8, nil},
		{"invalid: empty name", aidWith(func(d *equipment.TypeDefinition) { d.Name = "" }), -1, equipment.ErrInvalidType},
		{"invalid: long name", aidWith(func(d *equipment.TypeDefinition) { d.Name = strings.Repeat("n", 81) }), -1, equipment.ErrInvalidType},
		{"invalid: powered truck without a licence", aidWith(func(d *equipment.TypeDefinition) {
			d.Class, d.RequiresPreUseCheck = equipment.ClassPoweredTruck, true
			d.Checklist = equipment.Checklist{TemplateID: "truck-check", Version: 1}
		}), -1, equipment.ErrInvalidType},
		{"invalid: other code", aidWith(func(d *equipment.TypeDefinition) { d.Code = "other" }), -1, equipment.ErrInvalidType},
		{"invalid: checked without a checklist", aidWith(func(d *equipment.TypeDefinition) { d.RequiresPreUseCheck = true }), -1, equipment.ErrInvalidType},
		{"invalid: capability", aidWith(func(d *equipment.TypeDefinition) { d.Capabilities = []shared.Capability{"skill:pick"} }), -1, equipment.ErrInvalidCapabilities},
		{"invalid: foreign equip capability", aidWith(func(d *equipment.TypeDefinition) {
			d.Capabilities = []shared.Capability{"equip:reach-truck"}
		}), -1, equipment.ErrInvalidCapabilities},
		{"invalid: limits", aidWith(func(d *equipment.TypeDefinition) { d.Limits = equipment.Limits{Positions: 65} }), -1, equipment.ErrInvalidLimits},
	}
}

type typeCoverage struct{ ran map[string]int }

type typeHarness struct {
	ty      *equipment.Type
	cands   []candidate
	group   int
	class   equipment.Class
	version int64
	pending int
	cov     *typeCoverage
}

func (h *typeHarness) redefine(t *rapid.T) {
	c := rapid.SampledFrom(h.cands).Draw(t, "candidate")
	hasUnits := rapid.Bool().Draw(t, "hasUnits")
	err := h.ty.Redefine(t0, c.def, hasUnits)
	switch {
	case c.wantErr != nil:
		h.cov.ran["invalid"]++
		isErr(t, c.label, err, c.wantErr)
	case hasUnits && c.def.Class != h.class:
		h.cov.ran["has-units"]++
		isErr(t, c.label, err, equipment.ErrTypeHasUnits)
	case c.group == h.group:
		h.cov.ran["no-change"]++
		isErr(t, c.label, err, equipment.ErrNoChange)
	default:
		h.cov.ran["changed"]++
		if err != nil {
			t.Fatalf("Redefine(%s): %v", c.label, err)
		}
		h.group, h.class = c.group, c.def.Class
		h.version++
		h.pending++
	}
}

func (h *typeHarness) pull(t *rapid.T) {
	events := h.ty.PullEvents()
	if len(events) != h.pending {
		t.Fatalf("PullEvents returned %d events, model expects %d", len(events), h.pending)
	}
	for i, ev := range events {
		e, ok := ev.(equipment.TypeDefined)
		if !ok || e.Code != "order-picker-cart" || int64(e.Version) != h.version-int64(len(events)-1-i) {
			t.Fatalf("event %d = %#v, model version %d of %d", i, ev, h.version, len(events))
		}
	}
	h.pending = 0
}

func (h *typeHarness) check(t *rapid.T) {
	if int64(h.ty.Version()) != h.version || h.ty.Class() != h.class {
		t.Fatalf("type = v%d %s, model v%d %s", h.ty.Version(), h.ty.Class(), h.version, h.class)
	}
	want := mustType(t, h.cands[0].def)
	for _, c := range h.cands {
		if c.group == h.group {
			want = mustType(t, c.def)
			break
		}
	}
	if !reflect.DeepEqual(h.ty.Definition(), want.Definition()) {
		t.Fatalf("definition = %+v, want that of group %d: %+v", h.ty.Definition(), h.group, want.Definition())
	}
	own := shared.EquipCapability(h.ty.Code())
	found := false
	for _, c := range h.ty.Capabilities() {
		found = found || c == own
	}
	if !found {
		t.Fatalf("the type does not grant %s: %v", own, h.ty.Capabilities())
	}
	back, err := equipment.RestoreType(h.ty.Snapshot())
	if err != nil || !reflect.DeepEqual(back.Snapshot(), h.ty.Snapshot()) {
		t.Fatalf("Restore(Snapshot(type)) = %v, %v", back, err)
	}
}

func runTypeModel(t *rapid.T, cov *typeCoverage) {
	cands := candidates()
	h := &typeHarness{ty: mustType(t, cands[0].def), cands: cands, class: equipment.ClassMobileAid, version: 1, pending: 1, cov: cov}
	t.Repeat(map[string]func(*rapid.T){"redefine": h.redefine, "pull": h.pull, "": h.check})
}

func TestPropTypeAgainstAModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runTypeModel(t, &typeCoverage{ran: map[string]int{}}) })
}

func TestPropTypeModelCoverage(t *testing.T) {
	cov := &typeCoverage{ran: map[string]int{}}
	rapid.Check(t, func(t *rapid.T) { runTypeModel(t, cov) })
	for _, outcome := range []string{"invalid", "has-units", "no-change", "changed"} {
		if cov.ran[outcome] == 0 {
			t.Errorf("the model test never reached outcome %s", outcome)
		}
	}
}

func TestPropDefineTypeNeverLosesTheEquipCapability(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		code := rapid.StringMatching(`[a-z0-9][a-z0-9-]{0,39}`).Draw(t, "code")
		grants := rapid.SliceOfN(rapid.StringMatching(`(access:[A-Z][A-Z_]{0,9}|(access|hu)-?:?[a-z0-9-]{1,10})`), 0, 10).Draw(t, "grants")
		def := aidDef()
		def.Code = shared.TypeCode(code)
		for _, g := range grants {
			def.Capabilities = append(def.Capabilities, shared.Capability(g))
		}
		ty, err := equipment.DefineType(t0, def)
		if err != nil {
			return // refused: a malformed grant or too many; nothing to check
		}
		caps := ty.Capabilities()
		own := shared.EquipCapability(ty.Code())
		seen := map[shared.Capability]bool{}
		hasOwn := false
		for i, c := range caps {
			if seen[c] || (i > 0 && caps[i-1] >= c) || !c.Valid() {
				t.Fatalf("capabilities not sorted, unique and valid: %v", caps)
			}
			seen[c], hasOwn = true, hasOwn || c == own
		}
		if !hasOwn || len(caps) > 9 {
			t.Fatalf("capabilities = %v: own capability %v, count %d", caps, hasOwn, len(caps))
		}
	})
}
