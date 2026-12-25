package equipment_test

import (
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// FuzzDefineType feeds the free-form fields of a definition. The contract: never panic; an accepted
// definition satisfies the model's invariants and restores from its own snapshot.
func FuzzDefineType(f *testing.F) {
	f.Add("reach-truck", "Reach truck", "access:LIFT_HIGH", "reach-truck", 1600, 105, 1, "pre-use", 1)
	f.Add("", "", "", "", 0, 0, 0, "", 0)
	f.Add("a", " \x00 ", "equip:b", "\xff", -1, 301, 65, "A", -1)
	f.Fuzz(func(t *testing.T, code, name, capability, licence string, load, lift, positions int, template string, version int) {
		def := equipment.TypeDefinition{
			Code: shared.TypeCode(code), Name: name, Class: equipment.ClassPoweredTruck, Capabilities: []shared.Capability{shared.Capability(capability)},
			Limits: equipment.Limits{MaxLoadKg: load, MaxLiftHeightDm: lift, Positions: positions}, Licence: shared.QualificationName(licence),
			RequiresPreUseCheck: true, Checklist: equipment.Checklist{TemplateID: shared.TemplateID(template), Version: version},
		}
		ty, err := equipment.DefineType(t0, def)
		if err != nil {
			return
		}
		snap := ty.Snapshot()
		back, err := equipment.RestoreType(snap)
		if err != nil || back.Name() != ty.Name() || len(snap.Capabilities) == 0 || !ty.RequiresPreUseCheck() || ty.Licence() == "" {
			t.Fatalf("an accepted definition does not hold its invariants: %+v, %v", snap, err)
		}
	})
}

// FuzzRestoreUnit feeds a stored unit: never panic; an accepted snapshot restores to itself.
func FuzzRestoreUnit(f *testing.F) {
	f.Add(unitID, "WH1", "RT-01", "reach-truck", "AVAILABLE", "", 3)
	f.Add(unitID, "WH1", "RT-01", "reach-truck", "OUT_OF_SERVICE", "REPAIR", 1)
	f.Add("", "", "", "", "", "", 0)
	f.Fuzz(func(t *testing.T, id, site, code, typeCode, status, reason string, version int) {
		snap := equipment.UnitSnapshot{ID: id, Site: site, Code: code, TypeCode: typeCode, Status: status, OutOfServiceReason: reason, Version: int64(version)}
		if reason != "" {
			snap.OutOfServiceSince = t0
		}
		u, err := equipment.RestoreUnit(snap)
		if err != nil {
			return
		}
		again, err := equipment.RestoreUnit(u.Snapshot())
		if err != nil || again.Status() != u.Status() || again.Version() != u.Version() {
			t.Fatalf("an accepted snapshot does not restore to itself: %+v, %v", u.Snapshot(), err)
		}
	})
}
