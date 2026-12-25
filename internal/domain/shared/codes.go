package shared

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxSiteCodeLength is the longest site code, in bytes: a site is a btree key in Postgres.
	MaxSiteCodeLength = 64
	// MaxAssociateIDLength is the longest associate id, in bytes: an associate is a btree key too.
	MaxAssociateIDLength = 64
	// MaxQualificationNameLength is the longest qualification name, in bytes.
	MaxQualificationNameLength = 80
	// MaxUnitCodeLength is the longest unit code, in characters.
	MaxUnitCodeLength = 32
	// MaxTypeCodeLength is the longest type or template code, in characters.
	MaxTypeCodeLength = 40
	// MaxCapabilityNameLength is the longest capability name after its namespace, in characters.
	MaxCapabilityNameLength = 40
)

var (
	// ErrInvalidSiteCode is returned when a site code is blank, longer than 64 bytes, not valid UTF-8
	// or holds a control character.
	ErrInvalidSiteCode = errors.New("site code must be 1..64 bytes of valid UTF-8 without control characters")
	// ErrInvalidAssociateID is returned when an associate id is blank, longer than 64 bytes, not valid
	// UTF-8 or holds a control character.
	ErrInvalidAssociateID = errors.New("associate id must be 1..64 bytes of valid UTF-8 without control characters")
	// ErrInvalidQualificationName is returned when a qualification name is blank, longer than 80 bytes,
	// not valid UTF-8 or holds a control character.
	ErrInvalidQualificationName = errors.New("qualification name must be 1..80 bytes of valid UTF-8 without control characters")
	// ErrInvalidUnitCode is returned when a unit code is not 1..32 characters of [A-Za-z0-9._-]
	// starting with a letter or digit.
	ErrInvalidUnitCode = errors.New("unit code must be 1..32 characters of A-Z a-z 0-9 . _ -, starting with a letter or digit")
	// ErrInvalidTypeCode is returned when a type code is not 1..40 characters of [a-z0-9-] starting
	// with a lower-case letter or digit.
	ErrInvalidTypeCode = errors.New("type code must be 1..40 characters of a-z 0-9 -, starting with a lower-case letter or digit")
	// ErrInvalidTemplateID is returned when a checklist template id is not 1..40 characters of [a-z0-9-]
	// starting with a lower-case letter or digit.
	ErrInvalidTemplateID = errors.New("template id must be 1..40 characters of a-z 0-9 -, starting with a lower-case letter or digit")
	// ErrInvalidCapability is returned when a capability is not access:<CLASS> (an upper-case class,
	// [A-Z][A-Z_]{0,39}), hu:<unit> or equip:<type code> (1..40 characters of [a-z0-9-]).
	ErrInvalidCapability = errors.New("capability must be access:<CLASS> with 1..40 characters of A-Z _ starting with a letter, or hu:<name> or equip:<name> with 1..40 characters of a-z 0-9 -")
)

// validToken is the rule of every opaque identifier of the fleet: 1..limit bytes of valid UTF-8 with no
// control character. The value is not trimmed here; the constructors trim, Valid checks it was.
func validToken(v string, limit int) bool {
	if v == "" || len(v) > limit || !utf8.ValidString(v) {
		return false
	}
	return !strings.ContainsFunc(v, unicode.IsControl)
}

// validTrimmedToken is validToken for a value that must already be trimmed.
func validTrimmedToken(v string, limit int) bool {
	return v == strings.TrimSpace(v) && validToken(v, limit)
}

// SiteCode is the canonical site identifier of the fleet (for example "WH1"). The value is accepted as
// given after its surrounding whitespace is trimmed, provided it is 1..64 bytes of valid UTF-8 without a
// control character; this context never validates it against facility-layout.
type SiteCode string

// NewSiteCode trims the input and refuses a blank code, one longer than 64 bytes, one that is not valid
// UTF-8 and one with a control character.
func NewSiteCode(v string) (SiteCode, error) {
	trimmed := strings.TrimSpace(v)
	if !validToken(trimmed, MaxSiteCodeLength) {
		return "", ErrInvalidSiteCode
	}
	return SiteCode(trimmed), nil
}

// String returns the code.
func (s SiteCode) String() string { return string(s) }

// Valid reports whether the code is already trimmed and satisfies the site code rule.
func (s SiteCode) Valid() bool { return validTrimmedToken(string(s), MaxSiteCodeLength) }

// AssociateID is the opaque identity of an associate. It is accepted as given after its surrounding
// whitespace is trimmed, provided it is 1..64 bytes of valid UTF-8 without a control character; its case
// is preserved and two ids are the same only when they are equal byte for byte. It carries no name,
// contact detail or pay: those never enter this context.
type AssociateID string

// NewAssociateID trims the input and refuses a blank id, one longer than 64 bytes, one that is not valid
// UTF-8 and one with a control character.
func NewAssociateID(v string) (AssociateID, error) {
	trimmed := strings.TrimSpace(v)
	if !validToken(trimmed, MaxAssociateIDLength) {
		return "", ErrInvalidAssociateID
	}
	return AssociateID(trimmed), nil
}

// String returns the id.
func (a AssociateID) String() string { return string(a) }

// Valid reports whether the id is already trimmed and satisfies the associate id rule.
func (a AssociateID) Valid() bool { return validTrimmedToken(string(a), MaxAssociateIDLength) }

// QualificationName names the qualification a licence is held as. It is the same string workforce-scheduling
// keeps, so it is NOT normalised: the case is preserved and two names are the same only when they are equal
// byte for byte. The input is trimmed and must be 1..80 bytes of valid UTF-8 without a control character.
type QualificationName string

// NewQualificationName trims the input and refuses a blank name, one longer than 80 bytes, one that is not
// valid UTF-8 and one with a control character.
func NewQualificationName(v string) (QualificationName, error) {
	trimmed := strings.TrimSpace(v)
	if !validToken(trimmed, MaxQualificationNameLength) {
		return "", ErrInvalidQualificationName
	}
	return QualificationName(trimmed), nil
}

// String returns the name.
func (q QualificationName) String() string { return string(q) }

// Valid reports whether the name is already trimmed and satisfies the qualification name rule.
func (q QualificationName) Valid() bool {
	return validTrimmedToken(string(q), MaxQualificationNameLength)
}
