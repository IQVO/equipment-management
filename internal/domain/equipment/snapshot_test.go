package equipment_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

func TestTypeSnapshotRoundTrip(t *testing.T) {
	for _, def := range []equipment.TypeDefinition{truckDef(), aidDef()} {
		ty := mustType(t, def)
		snap := ty.Snapshot()
		back, err := equipment.RestoreType(snap)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back.Definition(), ty.Definition()) || back.Version() != ty.Version() || back.PullEvents() != nil {
			t.Fatalf("restored type differs: %+v vs %+v", back.Definition(), ty.Definition())
		}
		if !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("snapshot of the restored type differs: %+v vs %+v", back.Snapshot(), snap)
		}
	}
}

func TestTypeSnapshotCarriesTheStoredFields(t *testing.T) {
	snap := mustType(t, truckDef()).Snapshot()
	want := equipment.TypeSnapshot{
		Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:LIFT_HIGH", "equip:reach-truck", "hu:pallet"},
		MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1, Licence: "reach-truck", RequiresPreUseCheck: true, TemplateID: "pre-use-reach", TemplateVersion: 2, Version: 1,
	}
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot = %+v, want %+v", snap, want)
	}
	snap.Capabilities[0] = "hu:changed"
	if got := mustType(t, truckDef()).Snapshot().Capabilities[0]; got != "access:LIFT_HIGH" {
		t.Fatalf("a snapshot shares its slice: %q", got)
	}
}

func TestRestoreTypeRefusesBrokenSnapshots(t *testing.T) {
	good := func() equipment.TypeSnapshot { return mustType(t, truckDef()).Snapshot() }
	cases := map[string]func(*equipment.TypeSnapshot){
		"bad code":                 func(s *equipment.TypeSnapshot) { s.Code = "Bad" },
		"empty code":               func(s *equipment.TypeSnapshot) { s.Code = "" },
		"name not trimmed":         func(s *equipment.TypeSnapshot) { s.Name = " Reach truck" },
		"empty name":               func(s *equipment.TypeSnapshot) { s.Name = "" },
		"long name":                func(s *equipment.TypeSnapshot) { s.Name = strings.Repeat("a", 81) },
		"unknown class":            func(s *equipment.TypeSnapshot) { s.Class = "FORKLIFT" },
		"truck without check":      func(s *equipment.TypeSnapshot) { s.RequiresPreUseCheck = false },
		"truck without licence":    func(s *equipment.TypeSnapshot) { s.Licence = "" },
		"bad licence":              func(s *equipment.TypeSnapshot) { s.Licence = " x" },
		"check without checklist":  func(s *equipment.TypeSnapshot) { s.TemplateID, s.TemplateVersion = "", 0 },
		"half a checklist":         func(s *equipment.TypeSnapshot) { s.TemplateVersion = 0 },
		"bad limits":               func(s *equipment.TypeSnapshot) { s.Positions = 65 },
		"negative limits":          func(s *equipment.TypeSnapshot) { s.MaxLoadKg = -1 },
		"capability missing equip": func(s *equipment.TypeSnapshot) { s.Capabilities = []string{"access:LIFT_HIGH", "hu:pallet"} },
		"capabilities unsorted": func(s *equipment.TypeSnapshot) {
			s.Capabilities = []string{"hu:pallet", "equip:reach-truck", "access:LIFT_HIGH"}
		},
		"capabilities duplicated":  func(s *equipment.TypeSnapshot) { s.Capabilities = []string{"equip:reach-truck", "equip:reach-truck"} },
		"capability malformed":     func(s *equipment.TypeSnapshot) { s.Capabilities = []string{"equip:reach-truck", "pallet"} },
		"foreign equip capability": func(s *equipment.TypeSnapshot) { s.Capabilities = []string{"equip:other", "equip:reach-truck"} },
		"too many capabilities": func(s *equipment.TypeSnapshot) {
			s.Capabilities = []string{"equip:reach-truck"}
			for _, c := range "abcdefghi" {
				s.Capabilities = append(s.Capabilities, "hu:u-"+string(c))
			}
		},
		"version zero":     func(s *equipment.TypeSnapshot) { s.Version = 0 },
		"negative version": func(s *equipment.TypeSnapshot) { s.Version = -3 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			snap := good()
			mutate(&snap)
			ty, err := equipment.RestoreType(snap)
			isErr(t, name, err, equipment.ErrInvalidSnapshot)
			if ty != nil {
				t.Fatal("a refused snapshot returned a type")
			}
		})
	}
}

func TestRestoreTypeWrapsTheCause(t *testing.T) {
	snap := mustType(t, truckDef()).Snapshot()
	snap.Positions = 65
	_, err := equipment.RestoreType(snap)
	isErr(t, "wrapped cause", err, equipment.ErrInvalidLimits)
	isErr(t, "snapshot error", err, equipment.ErrInvalidSnapshot)
}

func TestUnitSnapshotRoundTrip(t *testing.T) {
	for _, status := range []equipment.Status{equipment.StatusAvailable, equipment.StatusInUse, equipment.StatusAwaitingInspection, equipment.StatusOutOfService, equipment.StatusCharging} {
		u := unitIn(t, status)
		snap := u.Snapshot()
		back, err := equipment.RestoreUnit(snap)
		if err != nil {
			t.Fatalf("%s: %v", status, err)
		}
		if !reflect.DeepEqual(back.Snapshot(), snap) || back.Status() != status || back.PullEvents() != nil {
			t.Fatalf("%s: restored %+v vs %+v", status, back.Snapshot(), snap)
		}
	}
}

func TestUnitSnapshotCarriesTheStoredFields(t *testing.T) {
	pass := t0.Add(-time.Hour)
	want := equipment.UnitSnapshot{ID: unitID, Site: site, Code: "RT-01", TypeCode: "reach-truck", Status: "CHARGING", LastPassAt: &pass, Version: 3}
	got := unitIn(t, equipment.StatusCharging).Snapshot()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot = %+v, want %+v", got, want)
	}
	oos := unitIn(t, equipment.StatusOutOfService).Snapshot()
	if oos.OutOfServiceReason != "REPAIR" || !oos.OutOfServiceSince.Equal(t0) || oos.LastPassAt != nil {
		t.Fatalf("out of service snapshot = %+v", oos)
	}
	// The snapshot holds its own copy of the pass.
	*got.LastPassAt = t0
	if p, _ := unitIn(t, equipment.StatusCharging).LastPassAt(); !p.Equal(pass) {
		t.Fatal("a snapshot shares its pass with the unit")
	}
}

func TestRestoreUnitRefusesBrokenSnapshots(t *testing.T) {
	pass := t0.Add(-time.Hour)
	zero := time.Time{}
	avail := func() equipment.UnitSnapshot { return unitIn(t, equipment.StatusAvailable).Snapshot() }
	oos := func() equipment.UnitSnapshot { return unitIn(t, equipment.StatusOutOfService).Snapshot() }
	awaiting := func() equipment.UnitSnapshot { return unitIn(t, equipment.StatusAwaitingInspection).Snapshot() }
	cases := map[string]func() equipment.UnitSnapshot{
		"bad id":                         func() equipment.UnitSnapshot { s := avail(); s.ID = "nope"; return s },
		"bad site":                       func() equipment.UnitSnapshot { s := avail(); s.Site = ""; return s },
		"site not trimmed":               func() equipment.UnitSnapshot { s := avail(); s.Site = " WH1"; return s },
		"bad code":                       func() equipment.UnitSnapshot { s := avail(); s.Code = "-x"; return s },
		"bad type code":                  func() equipment.UnitSnapshot { s := avail(); s.TypeCode = "Bad"; return s },
		"unknown status":                 func() equipment.UnitSnapshot { s := avail(); s.Status = "BROKEN"; return s },
		"empty status":                   func() equipment.UnitSnapshot { s := avail(); s.Status = ""; return s },
		"version zero":                   func() equipment.UnitSnapshot { s := avail(); s.Version = 0; return s },
		"reason while available":         func() equipment.UnitSnapshot { s := avail(); s.OutOfServiceReason = "REPAIR"; return s },
		"since while available":          func() equipment.UnitSnapshot { s := avail(); s.OutOfServiceSince = t0; return s },
		"zero pass":                      func() equipment.UnitSnapshot { s := avail(); s.LastPassAt = &zero; return s },
		"no reason while out of service": func() equipment.UnitSnapshot { s := oos(); s.OutOfServiceReason = ""; return s },
		"unknown reason":                 func() equipment.UnitSnapshot { s := oos(); s.OutOfServiceReason = "CLEANING"; return s },
		"no since while out of service":  func() equipment.UnitSnapshot { s := oos(); s.OutOfServiceSince = zero; return s },
		"pass while out of service":      func() equipment.UnitSnapshot { s := oos(); s.LastPassAt = &pass; return s },
		"pass while awaiting inspection": func() equipment.UnitSnapshot { s := awaiting(); s.LastPassAt = &pass; return s },
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			u, err := equipment.RestoreUnit(build())
			isErr(t, name, err, equipment.ErrInvalidSnapshot)
			if u != nil {
				t.Fatal("a refused snapshot returned a unit")
			}
		})
	}
	// Every system reason is a legal stored reason.
	for _, r := range []equipment.OutOfServiceReason{equipment.ReasonFailedInspection, equipment.ReasonDefectReported} {
		s := oos()
		s.OutOfServiceReason = string(r)
		if _, err := equipment.RestoreUnit(s); err != nil {
			t.Errorf("reason %s: %v", r, err)
		}
	}
	// A pass is legal in the statuses that keep one.
	for _, st := range []equipment.Status{equipment.StatusAvailable, equipment.StatusInUse, equipment.StatusCharging} {
		s := avail()
		s.Status, s.LastPassAt = string(st), &pass
		if _, err := equipment.RestoreUnit(s); err != nil {
			t.Errorf("status %s with a pass: %v", st, err)
		}
	}
}

func TestRestoreUnitWrapsTheCause(t *testing.T) {
	s := unitIn(t, equipment.StatusAvailable).Snapshot()
	s.Site = ""
	_, err := equipment.RestoreUnit(s)
	if !errors.Is(err, equipment.ErrInvalidSnapshot) {
		t.Fatalf("error = %v", err)
	}
}
