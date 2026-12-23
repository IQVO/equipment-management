package equipment

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

const maxNameLength = 80

// TypeDefinition is everything a person defines about a type. Code is the identity and never changes.
type TypeDefinition struct {
	Code  shared.TypeCode
	Name  string
	Class Class
	// Capabilities are the grants beyond the equip:<code> capability, at most eight. The type always
	// grants equip:<code> as well; naming it here changes nothing.
	Capabilities []shared.Capability
	Limits       Limits
	// Licence names the workforce qualification a driver needs; empty is none.
	Licence             shared.QualificationName
	RequiresPreUseCheck bool
	Checklist           Checklist
}

// normalise checks a definition and returns it in its stored form: the name trimmed and the capabilities
// sorted, unique and with the equip:<code> capability added.
func normalise(def TypeDefinition) (TypeDefinition, error) {
	if !def.Code.Valid() {
		return TypeDefinition{}, shared.ErrInvalidTypeCode
	}
	def.Name = strings.TrimSpace(def.Name)
	if !validName(def.Name) {
		return TypeDefinition{}, fmt.Errorf("%w: name must be 1..80 characters of valid UTF-8 without control characters", ErrInvalidType)
	}
	if !def.Limits.Valid() {
		return TypeDefinition{}, fmt.Errorf("%w: %+v", ErrInvalidLimits, def.Limits)
	}
	caps, err := normaliseCapabilities(def.Code, def.Capabilities)
	if err != nil {
		return TypeDefinition{}, err
	}
	def.Capabilities = caps
	if err := validateRules(def); err != nil {
		return TypeDefinition{}, fmt.Errorf("%w: %w", ErrInvalidType, err)
	}
	return def, nil
}

func validName(name string) bool {
	if name == "" || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	return utf8.RuneCountInString(name) <= maxNameLength
}

// normaliseCapabilities validates the grants and returns them sorted, unique and with equip:<code>.
func normaliseCapabilities(code shared.TypeCode, grants []shared.Capability) ([]shared.Capability, error) {
	own := shared.EquipCapability(code)
	out := []shared.Capability{own}
	for _, c := range grants {
		if !c.Valid() {
			return nil, fmt.Errorf("%w: %q: %w", ErrInvalidCapabilities, c, shared.ErrInvalidCapability)
		}
		if c.Namespace() == "equip" && c != own {
			return nil, fmt.Errorf("%w: %q is the capability of another type", ErrInvalidCapabilities, c)
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if len(out)-1 > maxCapabilitiesGrants {
		return nil, fmt.Errorf("%w: at most %d grants besides %s", ErrInvalidCapabilities, maxCapabilitiesGrants, own)
	}
	slices.Sort(out)
	return out, nil
}

// validateRules checks the class, licence, pre-use check and checklist rules.
func validateRules(def TypeDefinition) error {
	if !def.Class.Valid() {
		return fmt.Errorf("class %q is not POWERED_TRUCK, MOBILE_AID or DEVICE", def.Class)
	}
	if def.Licence != "" && !def.Licence.Valid() {
		return shared.ErrInvalidQualificationName
	}
	if !def.Checklist.Valid() {
		return fmt.Errorf("checklist %+v must be absent or a valid template id with a version of 1 or more", def.Checklist)
	}
	if def.RequiresPreUseCheck && def.Checklist.IsZero() {
		return fmt.Errorf("a type that requires a pre-use check pins a checklist template")
	}
	if def.Class == ClassPoweredTruck && (!def.RequiresPreUseCheck || def.Licence == "") {
		return fmt.Errorf("a powered truck requires a pre-use check and names a licence")
	}
	return nil
}

func sameDefinition(a, b TypeDefinition) bool {
	return a.Code == b.Code && a.Name == b.Name && a.Class == b.Class && slices.Equal(a.Capabilities, b.Capabilities) && a.Limits == b.Limits &&
		a.Licence == b.Licence && a.RequiresPreUseCheck == b.RequiresPreUseCheck && a.Checklist == b.Checklist
}

func (d TypeDefinition) clone() TypeDefinition {
	d.Capabilities = slices.Clone(d.Capabilities)
	return d
}
