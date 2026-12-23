package shared

import (
	"errors"
	"strings"
)

// uuidLength is the length of a canonical UUID string.
const uuidLength = 36

var (
	// ErrInvalidUnitID is returned when a unit id is not a canonical lower-case version 7 UUID.
	ErrInvalidUnitID = errors.New("unit id must be a canonical lower-case version 7 uuid")
	// ErrInvalidSessionID is returned when a session id is not a canonical lower-case version 7 UUID.
	ErrInvalidSessionID = errors.New("session id must be a canonical lower-case version 7 uuid")
	// ErrInvalidInspectionID is returned when an inspection id is not a canonical lower-case version 7 UUID.
	ErrInvalidInspectionID = errors.New("inspection id must be a canonical lower-case version 7 uuid")
)

// UnitID identifies one equipment unit: a canonical lower-case version 7 UUID. This package only validates
// it; the application mints it.
type UnitID string

// NewUnitID validates a unit id.
func NewUnitID(raw string) (UnitID, error) {
	if !validUUIDv7(raw) {
		return "", ErrInvalidUnitID
	}
	return UnitID(raw), nil
}

// String returns the id.
func (i UnitID) String() string { return string(i) }

// Valid reports whether the id is a canonical lower-case version 7 UUID.
func (i UnitID) Valid() bool { return validUUIDv7(string(i)) }

// SessionID identifies one equipment session: a canonical lower-case version 7 UUID.
type SessionID string

// NewSessionID validates a session id.
func NewSessionID(raw string) (SessionID, error) {
	if !validUUIDv7(raw) {
		return "", ErrInvalidSessionID
	}
	return SessionID(raw), nil
}

// String returns the id.
func (i SessionID) String() string { return string(i) }

// Valid reports whether the id is a canonical lower-case version 7 UUID.
func (i SessionID) Valid() bool { return validUUIDv7(string(i)) }

// InspectionID identifies one pre-use inspection: a canonical lower-case version 7 UUID.
type InspectionID string

// NewInspectionID validates an inspection id.
func NewInspectionID(raw string) (InspectionID, error) {
	if !validUUIDv7(raw) {
		return "", ErrInvalidInspectionID
	}
	return InspectionID(raw), nil
}

// String returns the id.
func (i InspectionID) String() string { return string(i) }

// Valid reports whether the id is a canonical lower-case version 7 UUID.
func (i InspectionID) Valid() bool { return validUUIDv7(string(i)) }

func validUUIDv7(v string) bool {
	if len(v) != uuidLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		switch i {
		case 8, 13, 18, 23:
			if v[i] != '-' {
				return false
			}
		case 14:
			if v[i] != '7' {
				return false
			}
		case 19:
			if !strings.ContainsRune("89ab", rune(v[i])) {
				return false
			}
		default:
			if !isLowerHex(v[i]) {
				return false
			}
		}
	}
	return true
}

func isLowerHex(b byte) bool { return b >= '0' && b <= '9' || b >= 'a' && b <= 'f' }
