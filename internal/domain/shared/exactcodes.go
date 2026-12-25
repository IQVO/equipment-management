package shared

import "strings"

// UnitCode is the code of one unit at a site (for example "RT-01"): 1..32 characters of A-Z a-z 0-9 . _ -,
// starting with a letter or digit. It is compared exactly; it is never trimmed or case-folded.
type UnitCode string

// NewUnitCode validates a unit code.
func NewUnitCode(v string) (UnitCode, error) {
	if !validUnitCode(v) {
		return "", ErrInvalidUnitCode
	}
	return UnitCode(v), nil
}

// String returns the code.
func (c UnitCode) String() string { return string(c) }

// Valid reports whether the code satisfies the unit code rule.
func (c UnitCode) Valid() bool { return validUnitCode(string(c)) }

func validUnitCode(v string) bool {
	if v == "" || len(v) > MaxUnitCodeLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		if !isAlnum(v[i]) && (i == 0 || (v[i] != '.' && v[i] != '_' && v[i] != '-')) {
			return false
		}
	}
	return true
}

// TypeCode is the code of an equipment type (for example "reach-truck"): 1..40 characters of a-z 0-9 -,
// starting with a lower-case letter or digit.
type TypeCode string

// NewTypeCode validates a type code.
func NewTypeCode(v string) (TypeCode, error) {
	if !validSlug(v) {
		return "", ErrInvalidTypeCode
	}
	return TypeCode(v), nil
}

// String returns the code.
func (c TypeCode) String() string { return string(c) }

// Valid reports whether the code satisfies the type code rule.
func (c TypeCode) Valid() bool { return validSlug(string(c)) }

// TemplateID is the id of a checklist template: the same shape as a type code.
type TemplateID string

// NewTemplateID validates a template id.
func NewTemplateID(v string) (TemplateID, error) {
	if !validSlug(v) {
		return "", ErrInvalidTemplateID
	}
	return TemplateID(v), nil
}

// String returns the id.
func (i TemplateID) String() string { return string(i) }

// Valid reports whether the id satisfies the template id rule.
func (i TemplateID) Valid() bool { return validSlug(string(i)) }

// validSlug is 1..40 characters of a-z 0-9 -, starting with a lower-case letter or digit.
func validSlug(v string) bool {
	if v == "" || len(v) > MaxTypeCodeLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		if !isLowerAlnum(v[i]) && (i == 0 || v[i] != '-') {
			return false
		}
	}
	return true
}

func isAlnum(b byte) bool { return isLowerAlnum(b) || b >= 'A' && b <= 'Z' }

func isLowerAlnum(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' }

// Capability is a namespaced grant. The grammar is per namespace and follows the vocabulary owner:
// access:<CLASS> takes an upper-case class (FLOOR, STEP, LIFT_LOW, LIFT_HIGH, VNA today), written as
// [A-Z][A-Z_]{0,39}; hu:<unit> and equip:<type code> take 1..40 characters of a-z 0-9 -. The access class is a
// pattern and not a closed list on purpose: the owner may add a class and this service must not need a release for
// it. The vocabulary belongs to process-path-management; this package validates the shape only.
type Capability string

// capabilityNamespaces is the closed set of namespaces a capability may have.
var capabilityNamespaces = [...]string{"access", "hu", "equip"}

// NewCapability validates a capability.
func NewCapability(v string) (Capability, error) {
	if !validCapability(v) {
		return "", ErrInvalidCapability
	}
	return Capability(v), nil
}

// EquipCapability returns the equip:<code> capability every unit of the type grants.
func EquipCapability(code TypeCode) Capability { return Capability("equip:" + string(code)) }

// String returns the capability.
func (c Capability) String() string { return string(c) }

// Valid reports whether the capability satisfies the capability rule.
func (c Capability) Valid() bool { return validCapability(string(c)) }

// Namespace returns the part before the colon: access, hu or equip.
func (c Capability) Namespace() string {
	ns, _, _ := strings.Cut(string(c), ":")
	return ns
}

// Name returns the part after the colon.
func (c Capability) Name() string {
	_, name, _ := strings.Cut(string(c), ":")
	return name
}

func validCapability(v string) bool {
	ns, name, found := strings.Cut(v, ":")
	if !found || name == "" || len(name) > MaxCapabilityNameLength {
		return false
	}
	known := false
	for _, n := range capabilityNamespaces {
		known = known || ns == n
	}
	if !known {
		return false
	}
	if ns == "access" {
		return validAccessClass(name)
	}
	for i := 0; i < len(name); i++ {
		if !isLowerAlnum(name[i]) && name[i] != '-' {
			return false
		}
	}
	return true
}

// validAccessClass is [A-Z][A-Z_]*: an upper-case letter first, then upper-case letters and underscores.
func validAccessClass(name string) bool {
	for i := 0; i < len(name); i++ {
		if !isUpper(name[i]) && (i == 0 || name[i] != '_') {
			return false
		}
	}
	return true
}

func isUpper(b byte) bool { return b >= 'A' && b <= 'Z' }
