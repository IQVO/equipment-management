package equipment_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func TestDefineTypeKeepsTheDefinitionAndAddsTheEquipCapability(t *testing.T) {
	ty := mustType(t, truckDef())
	if ty.Code() != "reach-truck" || ty.Name() != "Reach truck" || ty.Class() != equipment.ClassPoweredTruck || ty.Version() != 1 {
		t.Fatalf("type = %s %q %s v%d", ty.Code(), ty.Name(), ty.Class(), ty.Version())
	}
	want := []shared.Capability{"access:LIFT_HIGH", "equip:reach-truck", "hu:pallet"}
	if !reflect.DeepEqual(ty.Capabilities(), want) {
		t.Fatalf("capabilities = %v, want %v", ty.Capabilities(), want)
	}
	if ty.Limits() != (equipment.Limits{MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1}) || ty.Licence() != "reach-truck" || !ty.RequiresPreUseCheck() ||
		ty.Checklist() != (equipment.Checklist{TemplateID: "pre-use-reach", Version: 2}) {
		t.Fatalf("limits, licence or checklist lost: %+v", ty.Definition())
	}
}

func TestEveryTypeGrantsItsOwnEquipCapabilityEvenWithNoOtherGrant(t *testing.T) {
	ty := mustType(t, aidDef())
	if want := []shared.Capability{"equip:order-picker-cart"}; !reflect.DeepEqual(ty.Capabilities(), want) {
		t.Fatalf("capabilities = %v, want %v", ty.Capabilities(), want)
	}
}

func TestDefineTypeRaisesTypeDefinedAtVersionOne(t *testing.T) {
	ty := mustType(t, truckDef())
	e := onlyEvent[equipment.TypeDefined](t, ty.PullEvents())
	if e.EventName() != "TypeDefined" || e.Code != "reach-truck" || e.Name != "Reach truck" || e.Class != equipment.ClassPoweredTruck || e.Version != 1 || !e.OccurredAt.Equal(t0) {
		t.Fatalf("event = %+v", e)
	}
	if !reflect.DeepEqual(e.Capabilities, ty.Capabilities()) || e.Limits != ty.Limits() || e.Licence != "reach-truck" || !e.RequiresPreUseCheck || e.Checklist != ty.Checklist() {
		t.Fatalf("event does not carry the full definition: %+v", e)
	}
	if again := ty.PullEvents(); again != nil {
		t.Fatalf("a second PullEvents returned %v", again)
	}
}

func TestCapabilitiesAreNormalised(t *testing.T) {
	def := aidDef()
	def.Capabilities = []shared.Capability{"hu:pallet", "access:STEP", "hu:pallet", "equip:order-picker-cart", "access:FLOOR"}
	ty := mustType(t, def)
	want := []shared.Capability{"access:FLOOR", "access:STEP", "equip:order-picker-cart", "hu:pallet"}
	if !reflect.DeepEqual(ty.Capabilities(), want) {
		t.Fatalf("capabilities = %v, want sorted, unique and with the own equip capability: %v", ty.Capabilities(), want)
	}
}

func TestCapabilityCountAndShape(t *testing.T) {
	eight := make([]shared.Capability, 8)
	for i := range eight {
		eight[i] = shared.Capability("hu:unit-" + string(rune('a'+i)))
	}
	def := aidDef()
	def.Capabilities = eight
	if ty := mustType(t, def); len(ty.Capabilities()) != 9 {
		t.Fatalf("eight grants and the equip capability = %d, want 9", len(ty.Capabilities()))
	}
	def.Capabilities = append(append([]shared.Capability{}, eight...), "hu:unit-i")
	if _, err := equipment.DefineType(t0, def); err == nil {
		t.Fatal("nine grants beyond the equip capability were accepted")
	} else {
		isErr(t, "nine grants", err, equipment.ErrInvalidCapabilities)
	}
	// Duplicates and the own equip capability do not count towards the eight.
	def.Capabilities = append(append([]shared.Capability{}, eight...), "hu:unit-a", "equip:order-picker-cart")
	mustType(t, def)
	for _, bad := range []shared.Capability{"", "skill:pick", "hu:UPPER", "equip:other-truck", "access:", "access:lift-high", "access:Lift_High", "access:floor", "hu:LIFT_HIGH"} {
		def.Capabilities = []shared.Capability{bad}
		_, err := equipment.DefineType(t0, def)
		isErr(t, "capability "+string(bad), err, equipment.ErrInvalidCapabilities)
	}
}

func TestNameRules(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string // "" = refused
	}{
		{"plain", "Reach truck", "Reach truck"},
		{"trimmed", "  Reach truck\t", "Reach truck"},
		{"eighty characters", strings.Repeat("a", 80), strings.Repeat("a", 80)},
		{"eighty multi-byte characters", strings.Repeat("\u00e9", 80), strings.Repeat("\u00e9", 80)},
		{"eighty-one characters", strings.Repeat("a", 81), ""},
		{"eighty-one multi-byte characters", strings.Repeat("\u00e9", 81), ""},
		{"empty", "", ""},
		{"blank", " \t", ""},
		{"control character", "a\x00b", ""},
		{"newline inside", "a\nb", ""},
		{"invalid utf-8", "a\xffb", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			def := aidDef()
			def.Name = c.in
			ty, err := equipment.DefineType(t0, def)
			if c.want == "" {
				isErr(t, "name", err, equipment.ErrInvalidType)
				return
			}
			if err != nil || ty.Name() != c.want {
				t.Fatalf("DefineType name %q = %v, %v; want %q", c.in, ty, err, c.want)
			}
		})
	}
}

func TestClassRules(t *testing.T) {
	def := truckDef()
	def.Class = "FORKLIFT"
	_, err := equipment.DefineType(t0, def)
	isErr(t, "unknown class", err, equipment.ErrInvalidType)

	def = truckDef()
	def.Class = ""
	_, err = equipment.DefineType(t0, def)
	isErr(t, "empty class", err, equipment.ErrInvalidType)

	def = truckDef()
	def.RequiresPreUseCheck = false
	_, err = equipment.DefineType(t0, def)
	isErr(t, "powered truck without a pre-use check", err, equipment.ErrInvalidType)

	def = truckDef()
	def.Licence = ""
	_, err = equipment.DefineType(t0, def)
	isErr(t, "powered truck without a licence", err, equipment.ErrInvalidType)

	for _, class := range []equipment.Class{equipment.ClassMobileAid, equipment.ClassDevice} {
		def = truckDef()
		def.Class = class
		def.Licence = ""
		def.RequiresPreUseCheck = false
		def.Checklist = equipment.Checklist{}
		if ty := mustType(t, def); ty.Class() != class || ty.RequiresPreUseCheck() || ty.Licence() != "" {
			t.Fatalf("class %s: %+v", class, ty.Definition())
		}
	}
}

func TestLicenceRules(t *testing.T) {
	def := aidDef()
	def.Licence = "reach-truck"
	if ty := mustType(t, def); ty.Licence() != "reach-truck" {
		t.Fatalf("a mobile aid may carry a licence: %q", ty.Licence())
	}
	for _, bad := range []shared.QualificationName{" reach", "reach ", "a\x00", shared.QualificationName(strings.Repeat("a", 81))} {
		def.Licence = bad
		_, err := equipment.DefineType(t0, def)
		isErr(t, "licence "+string(bad), err, equipment.ErrInvalidType)
	}
	def.Licence = shared.QualificationName(strings.Repeat("a", 80))
	mustType(t, def)
}

func TestChecklistRules(t *testing.T) {
	cases := []struct {
		name     string
		requires bool
		list     equipment.Checklist
		ok       bool
	}{
		{"required with a pinned pair", true, equipment.Checklist{TemplateID: "pre-use", Version: 1}, true},
		{"required with none", true, equipment.Checklist{}, false},
		{"not required with none", false, equipment.Checklist{}, true},
		{"not required with a pinned pair", false, equipment.Checklist{TemplateID: "pre-use", Version: 7}, true},
		{"id without a version", false, equipment.Checklist{TemplateID: "pre-use"}, false},
		{"version without an id", false, equipment.Checklist{Version: 1}, false},
		{"version zero with an id", true, equipment.Checklist{TemplateID: "pre-use", Version: 0}, false},
		{"negative version", false, equipment.Checklist{TemplateID: "pre-use", Version: -1}, false},
		{"bad template id", false, equipment.Checklist{TemplateID: "Pre Use", Version: 1}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			def := aidDef()
			def.RequiresPreUseCheck, def.Checklist = c.requires, c.list
			_, err := equipment.DefineType(t0, def)
			if c.ok != (err == nil) {
				t.Fatalf("DefineType = %v, want ok=%v", err, c.ok)
			}
			if !c.ok {
				isErr(t, c.name, err, equipment.ErrInvalidType)
			}
		})
	}
}

func TestLimitsRules(t *testing.T) {
	ok := []equipment.Limits{{}, {MaxLoadKg: 1}, {MaxLoadKg: 100000}, {MaxLiftHeightDm: 1}, {MaxLiftHeightDm: 300}, {Positions: 1}, {Positions: 64},
		{MaxLoadKg: 2500, MaxLiftHeightDm: 120, Positions: 2}}
	bad := []equipment.Limits{{MaxLoadKg: -1}, {MaxLoadKg: 100001}, {MaxLiftHeightDm: -1}, {MaxLiftHeightDm: 301}, {Positions: -1}, {Positions: 65}}
	for _, l := range ok {
		def := aidDef()
		def.Limits = l
		if ty := mustType(t, def); ty.Limits() != l || !l.Valid() {
			t.Errorf("limits %+v: got %+v, Valid %v", l, ty.Limits(), l.Valid())
		}
	}
	for _, l := range bad {
		def := aidDef()
		def.Limits = l
		_, err := equipment.DefineType(t0, def)
		isErr(t, "limits", err, equipment.ErrInvalidLimits)
		if l.Valid() {
			t.Errorf("limits %+v reported Valid", l)
		}
	}
	if !(equipment.Limits{}).IsZero() || (equipment.Limits{Positions: 1}).IsZero() || (equipment.Limits{MaxLoadKg: 1}).IsZero() || (equipment.Limits{MaxLiftHeightDm: 1}).IsZero() {
		t.Fatal("Limits.IsZero is wrong")
	}
}

func TestTypeCodeMustBeValid(t *testing.T) {
	def := aidDef()
	def.Code = "Bad Code"
	_, err := equipment.DefineType(t0, def)
	isErr(t, "type code", err, shared.ErrInvalidTypeCode)
}

func TestAccessorsReturnCopies(t *testing.T) {
	def := truckDef()
	ty := mustType(t, def)
	def.Capabilities[0] = "hu:changed"
	ty.Capabilities()[0] = "hu:changed"
	ty.Definition().Capabilities[0] = "hu:changed"
	if got := ty.Capabilities()[0]; got != "access:LIFT_HIGH" {
		t.Fatalf("a caller changed the type through a slice: %q", got)
	}
	e := onlyEvent[equipment.TypeDefined](t, ty.PullEvents())
	e.Capabilities[0] = "hu:changed"
	if got := ty.Capabilities()[0]; got != "access:LIFT_HIGH" {
		t.Fatalf("an event shares its slice with the type: %q", got)
	}
}

func TestAwaitsInspection(t *testing.T) {
	truck, aid := mustType(t, truckDef()), mustType(t, aidDef())
	for _, c := range []struct {
		ty   *equipment.Type
		gate bool
		want bool
	}{{truck, true, true}, {truck, false, false}, {aid, true, false}, {aid, false, false}} {
		if got := c.ty.AwaitsInspection(c.gate); got != c.want {
			t.Errorf("%s AwaitsInspection(%v) = %v, want %v", c.ty.Code(), c.gate, got, c.want)
		}
	}
}

func TestRedefineRaisesTheVersionAndAnEvent(t *testing.T) {
	ty := mustType(t, truckDef())
	ty.PullEvents()
	def := truckDef()
	def.Name = "Reach truck (narrow aisle)"
	def.Limits.MaxLoadKg = 1800
	def.Capabilities = []shared.Capability{"access:VNA"}
	if err := ty.Redefine(t0.Add(time.Hour), def, true); err != nil {
		t.Fatal(err)
	}
	if ty.Version() != 2 || ty.Name() != "Reach truck (narrow aisle)" || ty.Limits().MaxLoadKg != 1800 {
		t.Fatalf("redefined type = v%d %q %+v", ty.Version(), ty.Name(), ty.Limits())
	}
	e := onlyEvent[equipment.TypeDefined](t, ty.PullEvents())
	if e.Version != 2 || e.Name != "Reach truck (narrow aisle)" || !e.OccurredAt.Equal(t0.Add(time.Hour)) ||
		!reflect.DeepEqual(e.Capabilities, []shared.Capability{"access:VNA", "equip:reach-truck"}) {
		t.Fatalf("event = %+v", e)
	}
}

func TestRedefineRefusals(t *testing.T) {
	ty := mustType(t, truckDef())
	ty.PullEvents()

	isErr(t, "no change", ty.Redefine(t0, ty.Definition(), false), equipment.ErrNoChange)
	same := truckDef()
	same.Capabilities = []shared.Capability{"hu:pallet", "access:LIFT_HIGH", "equip:reach-truck"}
	isErr(t, "same definition, other capability order", ty.Redefine(t0, same, true), equipment.ErrNoChange)

	other := truckDef()
	other.Code = "counterbalance"
	isErr(t, "other code", ty.Redefine(t0, other, false), equipment.ErrInvalidType)

	invalid := truckDef()
	invalid.Name = ""
	isErr(t, "invalid definition", ty.Redefine(t0, invalid, false), equipment.ErrInvalidType)
	badLimits := truckDef()
	badLimits.Limits.Positions = 65
	isErr(t, "invalid limits", ty.Redefine(t0, badLimits, false), equipment.ErrInvalidLimits)

	changed := truckDef()
	changed.Class = equipment.ClassMobileAid
	changed.RequiresPreUseCheck, changed.Licence, changed.Checklist = false, "", equipment.Checklist{}
	isErr(t, "class change with units", ty.Redefine(t0, changed, true), equipment.ErrTypeHasUnits)
	if ty.Class() != equipment.ClassPoweredTruck || ty.Version() != 1 || ty.PullEvents() != nil {
		t.Fatal("a refused redefinition changed the type or raised an event")
	}
	// Without units the class may change.
	if err := ty.Redefine(t0, changed, false); err != nil || ty.Class() != equipment.ClassMobileAid || ty.Version() != 2 {
		t.Fatalf("class change without units: %v, class %s, v%d", err, ty.Class(), ty.Version())
	}
	// With units everything else may change, including the pre-use check.
	next := changed
	next.RequiresPreUseCheck, next.Checklist = true, equipment.Checklist{TemplateID: "pre-use", Version: 1}
	if err := ty.Redefine(t0, next, true); err != nil || !ty.RequiresPreUseCheck() || ty.Version() != 3 {
		t.Fatalf("pre-use change with units: %v", err)
	}
}
