package equipment_test

import (
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// fataler is what the helpers need of a *testing.T and of a *rapid.T alike.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

const (
	unitID = "0194f3c2-7b1a-7c3e-8a5d-1234567890ab"
	site   = "WH1"
)

var t0 = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

// truckDef is a complete, valid powered truck definition.
func truckDef() equipment.TypeDefinition {
	return equipment.TypeDefinition{
		Code:                "reach-truck",
		Name:                "Reach truck",
		Class:               equipment.ClassPoweredTruck,
		Capabilities:        []shared.Capability{"access:lift-high", "hu:pallet"},
		Limits:              equipment.Limits{MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1},
		Licence:             "reach-truck",
		RequiresPreUseCheck: true,
		Checklist:           equipment.Checklist{TemplateID: "pre-use-reach", Version: 2},
	}
}

// aidDef is a complete, valid mobile aid definition: no licence, no pre-use check.
func aidDef() equipment.TypeDefinition {
	return equipment.TypeDefinition{Code: "order-picker-cart", Name: "Picking cart", Class: equipment.ClassMobileAid}
}

func mustType(t fataler, def equipment.TypeDefinition) *equipment.Type {
	t.Helper()
	ty, err := equipment.DefineType(t0, def)
	if err != nil {
		t.Fatalf("DefineType(%+v): %v", def, err)
	}
	return ty
}

// mustUnit registers a unit of the given type; gate is the site's pre-use gate.
func mustUnit(t fataler, ty *equipment.Type, gate bool) *equipment.Unit {
	t.Helper()
	u, err := equipment.RegisterUnit(t0, unitID, site, "RT-01", ty, gate)
	if err != nil {
		t.Fatalf("RegisterUnit: %v", err)
	}
	return u
}

// unitIn returns a unit restored in the given status, for the states no command here reaches.
func unitIn(t fataler, status equipment.Status) *equipment.Unit {
	t.Helper()
	snap := equipment.UnitSnapshot{ID: unitID, Site: site, Code: "RT-01", TypeCode: "reach-truck", Status: string(status), Version: 3}
	switch status {
	case equipment.StatusOutOfService:
		snap.OutOfServiceReason, snap.OutOfServiceSince = string(equipment.ReasonRepair), t0
	case equipment.StatusAwaitingInspection:
	default:
		pass := t0.Add(-time.Hour)
		snap.LastPassAt = &pass
	}
	u, err := equipment.RestoreUnit(snap)
	if err != nil {
		t.Fatalf("RestoreUnit(%s): %v", status, err)
	}
	return u
}

func isErr(t fataler, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: error = %v, want %v", what, err, want)
	}
}

func onlyEvent[E equipment.Event](t fataler, events []equipment.Event) E {
	t.Helper()
	if len(events) != 1 {
		t.Fatalf("events = %v, want exactly one", events)
	}
	e, ok := events[0].(E)
	if !ok {
		t.Fatalf("event %T is not the expected type", events[0])
	}
	return e
}
