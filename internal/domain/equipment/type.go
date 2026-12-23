package equipment

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Type is a kind of equipment, global to the fleet and keyed by its code: a reach truck is the same type at
// every site.
type Type struct {
	def     TypeDefinition // stored form: see normalise
	version shared.Version
	events  []Event
}

// DefineType defines a new type at version 1 and raises TypeDefined. now stamps the event.
func DefineType(now time.Time, def TypeDefinition) (*Type, error) {
	stored, err := normalise(def)
	if err != nil {
		return nil, err
	}
	t := &Type{def: stored, version: 1}
	t.raiseDefined(now)
	return t, nil
}

// Redefine replaces the definition. The code is the identity and cannot change (ErrInvalidType); the class
// cannot change while hasUnits (ErrTypeHasUnits); a definition equal to the current one is ErrNoChange. An
// effective change raises the version by one and raises TypeDefined.
func (t *Type) Redefine(now time.Time, def TypeDefinition, hasUnits bool) error {
	stored, err := normalise(def)
	if err != nil {
		return err
	}
	if stored.Code != t.def.Code {
		return ErrInvalidType
	}
	if hasUnits && stored.Class != t.def.Class {
		return ErrTypeHasUnits
	}
	if sameDefinition(stored, t.def) {
		return ErrNoChange
	}
	t.def = stored
	t.version = t.version.Next()
	t.raiseDefined(now)
	return nil
}

func (t *Type) raiseDefined(now time.Time) {
	d := t.def.clone()
	t.events = append(t.events, TypeDefined{
		Code: d.Code, Name: d.Name, Class: d.Class, Capabilities: d.Capabilities, Limits: d.Limits, Licence: d.Licence,
		RequiresPreUseCheck: d.RequiresPreUseCheck, Checklist: d.Checklist, Version: t.version, OccurredAt: now,
	})
}

// PullEvents returns the events raised since the last call and forgets them.
func (t *Type) PullEvents() []Event {
	events := t.events
	t.events = nil
	return events
}

// Code returns the type code.
func (t *Type) Code() shared.TypeCode { return t.def.Code }

// Name returns the name.
func (t *Type) Name() string { return t.def.Name }

// Class returns the class.
func (t *Type) Class() Class { return t.def.Class }

// Capabilities returns a copy of the grants: sorted, unique and always including equip:<code>.
func (t *Type) Capabilities() []shared.Capability { return t.def.clone().Capabilities }

// Limits returns the limits.
func (t *Type) Limits() Limits { return t.def.Limits }

// Licence returns the qualification a driver needs; empty is none.
func (t *Type) Licence() shared.QualificationName { return t.def.Licence }

// RequiresPreUseCheck reports whether a unit of the type is inspected before use.
func (t *Type) RequiresPreUseCheck() bool { return t.def.RequiresPreUseCheck }

// Checklist returns the pinned checklist template; the zero value is none.
func (t *Type) Checklist() Checklist { return t.def.Checklist }

// Version returns the version of the type.
func (t *Type) Version() shared.Version { return t.version }

// Definition returns the stored definition, with the equip:<code> capability included.
func (t *Type) Definition() TypeDefinition { return t.def.clone() }

// AwaitsInspection reports whether a unit of this type starts, or returns to service, in AWAITING_INSPECTION
// under a site whose pre-use gate is preUseGate: the type requires a check and the gate is on.
func (t *Type) AwaitsInspection(preUseGate bool) bool { return t.def.RequiresPreUseCheck && preUseGate }
