package session_test

import (
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// fataler is what the helpers need of a *testing.T and of a *rapid.T alike.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

const (
	site     = "WH1"
	unitID   = "0194f3c2-7b1a-7c3e-8a5d-1234567890ab"
	otherID  = "0194f3c2-7b1a-7c3e-8a5d-1234567890ac"
	sessID   = "0194f3c2-7b1a-7c3e-8a5d-1234567890b1"
	sessID2  = "0194f3c2-7b1a-7c3e-8a5d-1234567890b2"
	ana      = shared.AssociateID("assoc-ana")
	bo       = shared.AssociateID("assoc-bo")
	reachQ   = shared.QualificationName("reach-truck")
	truckTyp = shared.TypeCode("reach-truck")
	aidTyp   = shared.TypeCode("order-picker-cart")
)

var (
	t0   = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	hour = time.Hour
)

func mustType(t fataler, def equipment.TypeDefinition) *equipment.Type {
	t.Helper()
	ty, err := equipment.DefineType(t0, def)
	if err != nil {
		t.Fatalf("DefineType(%+v): %v", def, err)
	}
	return ty
}

// truck is a powered truck that needs a licence and a pre-use check; aid needs neither.
func truck(t fataler) *equipment.Type {
	t.Helper()
	return mustType(t, equipment.TypeDefinition{
		Code: truckTyp, Name: "Reach truck", Class: equipment.ClassPoweredTruck, Capabilities: []shared.Capability{"access:lift-high", "hu:pallet"},
		Limits: equipment.Limits{MaxLoadKg: 1600, Positions: 1}, Licence: reachQ, RequiresPreUseCheck: true,
		Checklist: equipment.Checklist{TemplateID: "pre-use-reach", Version: 1},
	})
}

func aid(t fataler) *equipment.Type {
	t.Helper()
	return mustType(t, equipment.TypeDefinition{Code: aidTyp, Name: "Picking cart", Class: equipment.ClassMobileAid})
}

// unitIn restores a unit of the type in a status; pass is the instant of its last pass (zero: none), which is
// only kept where the status can hold one.
func unitIn(t fataler, ty *equipment.Type, id string, status equipment.Status, pass time.Time) *equipment.Unit {
	t.Helper()
	snap := equipment.UnitSnapshot{ID: id, Site: site, Code: "RT-01", TypeCode: ty.Code().String(), Status: string(status), Version: 3}
	switch status {
	case equipment.StatusOutOfService:
		snap.OutOfServiceReason, snap.OutOfServiceSince = string(equipment.ReasonRepair), t0
	case equipment.StatusAwaitingInspection:
	default:
		if !pass.IsZero() {
			snap.LastPassAt = &pass
		}
	}
	u, err := equipment.RestoreUnit(snap)
	if err != nil {
		t.Fatalf("RestoreUnit(%s): %v", status, err)
	}
	return u
}

func settingsOf(licenceCheck, gate bool) policy.Settings {
	s := policy.DefaultSettings()
	s.LicenceCheck, s.PreUseGate = licenceCheck, gate
	return s
}

func policyWith(t fataler, s policy.Settings) *policy.Policy {
	t.Helper()
	p, err := policy.Default(site)
	if err != nil {
		t.Fatalf("policy.Default: %v", err)
	}
	if _, err := p.Change(s, true); err != nil {
		t.Fatalf("Change(%+v): %v", s, err)
	}
	return p
}

// standing builds the copy of Ana's reach-truck licence from one event.
func standing(t fataler, ev licence.Event) *licence.Standing {
	t.Helper()
	s, _, err := licence.Apply(nil, ev)
	if err != nil {
		t.Fatalf("licence.Apply(%+v): %v", ev, err)
	}
	return &s
}

func validLicence(t fataler, who shared.AssociateID) *licence.Standing {
	return standing(t, licence.Granted{Associate: who, Qualification: reachQ, ValidFrom: t0.Add(-24 * hour), Version: 1})
}

// activeSession restores an ACTIVE session of the associate on the unit, started at t0.
func activeSession(t fataler, id, unit string, who shared.AssociateID, ty *equipment.Type) *session.Session {
	t.Helper()
	caps := make([]string, 0, 3)
	for _, c := range ty.Capabilities() {
		caps = append(caps, c.String())
	}
	s, err := session.Restore(session.Snapshot{
		ID: id, UnitID: unit, Site: site, UnitCode: "RT-01", TypeCode: ty.Code().String(), AssociateID: who.String(),
		Capabilities: caps, Positions: ty.Limits().Positions, MaxLoadKg: ty.Limits().MaxLoadKg,
		Status: string(session.StatusActive), StartedAt: t0, Version: 1,
	})
	if err != nil {
		t.Fatalf("session.Restore: %v", err)
	}
	return s
}

func isErr(t fataler, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: error = %v, want %v", what, err, want)
	}
}

func onlyEvent[E session.Event](t fataler, events []session.Event) E {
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

// endedSession restores an ENDED session of Bo on a unit other than the one under test.
func endedSession(t fataler, ty *equipment.Type) *session.Session {
	t.Helper()
	end := t0.Add(hour)
	s, err := session.Restore(session.Snapshot{
		ID: sessID2, UnitID: otherID, Site: site, UnitCode: "RT-02", TypeCode: ty.Code().String(), AssociateID: bo.String(),
		Capabilities: []string{"equip:" + ty.Code().String()}, Status: string(session.StatusEnded), StartedAt: t0, EndedAt: &end,
		EndedReason: string(session.ReasonOperator), Version: 2,
	})
	if err != nil {
		t.Fatalf("session.Restore: %v", err)
	}
	return s
}

func onlyUnitEvent[E equipment.Event](t fataler, events []equipment.Event) E {
	t.Helper()
	if len(events) != 1 {
		t.Fatalf("unit events = %v, want exactly one", events)
	}
	e, ok := events[0].(E)
	if !ok {
		t.Fatalf("unit event %T is not the expected type", events[0])
	}
	return e
}
