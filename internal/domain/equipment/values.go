package equipment

import "github.com/claudioed/equipment-management/internal/domain/shared"

const (
	maxLoadKgCeiling      = 100000
	maxLiftHeightCeiling  = 300 // decimetres: 30.0 m
	maxPositionsCeiling   = 64
	maxCapabilitiesGrants = 8
)

// Limits are the optional limits of a type. A zero field is absent.
type Limits struct {
	// MaxLoadKg is the rated load, 1..100000 kg.
	MaxLoadKg int
	// MaxLiftHeightDm is the lift height in decimetres (tenths of a metre), 1..300: 0.1 m to 30.0 m.
	MaxLiftHeightDm int
	// Positions is how many pallet or tote positions the unit carries, 1..64.
	Positions int
}

// IsZero reports whether no limit is set.
func (l Limits) IsZero() bool { return l == Limits{} }

// Valid reports whether every limit that is set is inside its range.
func (l Limits) Valid() bool {
	return inRangeOrAbsent(l.MaxLoadKg, maxLoadKgCeiling) && inRangeOrAbsent(l.MaxLiftHeightDm, maxLiftHeightCeiling) && inRangeOrAbsent(l.Positions, maxPositionsCeiling)
}

func inRangeOrAbsent(v, ceiling int) bool { return v == 0 || (v >= 1 && v <= ceiling) }

// Checklist pins the version of the checklist template a type is inspected with. The zero value is absent.
type Checklist struct {
	TemplateID shared.TemplateID
	Version    int
}

// IsZero reports whether no template is pinned.
func (c Checklist) IsZero() bool { return c == Checklist{} }

// Valid reports whether the pair is absent or complete.
func (c Checklist) Valid() bool { return c.IsZero() || (c.TemplateID.Valid() && c.Version >= 1) }
