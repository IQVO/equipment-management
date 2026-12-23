package equipment

import (
	"fmt"
	"slices"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// TypeSnapshot is the persisted form of a Type. A zero limit is absent and a zero template is none.
type TypeSnapshot struct {
	Code                string
	Name                string
	Class               string
	Capabilities        []string
	MaxLoadKg           int
	MaxLiftHeightDm     int
	Positions           int
	Licence             string
	RequiresPreUseCheck bool
	TemplateID          string
	TemplateVersion     int
	Version             int64
}

// Snapshot returns the persisted form of the type. Pending events are not part of it.
func (t *Type) Snapshot() TypeSnapshot {
	d := t.def
	caps := make([]string, len(d.Capabilities))
	for i, c := range d.Capabilities {
		caps[i] = c.String()
	}
	return TypeSnapshot{
		Code: d.Code.String(), Name: d.Name, Class: string(d.Class), Capabilities: caps, MaxLoadKg: d.Limits.MaxLoadKg,
		MaxLiftHeightDm: d.Limits.MaxLiftHeightDm, Positions: d.Limits.Positions, Licence: d.Licence.String(),
		RequiresPreUseCheck: d.RequiresPreUseCheck, TemplateID: d.Checklist.TemplateID.String(), TemplateVersion: d.Checklist.Version,
		Version: int64(t.version),
	}
}

// RestoreType rebuilds a type from its snapshot and re-checks every invariant; any broken invariant is
// ErrInvalidSnapshot (wrapping the cause when there is one). The restored type has no pending events.
func RestoreType(s TypeSnapshot) (*Type, error) {
	grants := make([]shared.Capability, len(s.Capabilities))
	for i, c := range s.Capabilities {
		grants[i] = shared.Capability(c)
	}
	stored, err := normalise(TypeDefinition{
		Code: shared.TypeCode(s.Code), Name: s.Name, Class: Class(s.Class), Capabilities: grants,
		Limits:  Limits{MaxLoadKg: s.MaxLoadKg, MaxLiftHeightDm: s.MaxLiftHeightDm, Positions: s.Positions},
		Licence: shared.QualificationName(s.Licence), RequiresPreUseCheck: s.RequiresPreUseCheck,
		Checklist: Checklist{TemplateID: shared.TemplateID(s.TemplateID), Version: s.TemplateVersion},
	})
	if err != nil {
		return nil, snapshotError(err)
	}
	// The stored form is canonical: a name that was not trimmed or grants that were not sorted and unique
	// were not written by this package.
	if stored.Name != s.Name || !slices.Equal(stored.Capabilities, grants) || s.Version < 1 {
		return nil, ErrInvalidSnapshot
	}
	return &Type{def: stored, version: shared.Version(s.Version)}, nil
}

func snapshotError(cause error) error { return fmt.Errorf("%w: %w", ErrInvalidSnapshot, cause) }
