package shared

import (
	"errors"
	"strings"
)

// MaxStationIDLength is the longest station id, in bytes.
const MaxStationIDLength = 64

// ErrInvalidStationID is returned when a station id is blank, longer than 64 bytes, not valid UTF-8 or holds a
// control character.
var ErrInvalidStationID = errors.New("station id must be 1..64 bytes of valid UTF-8 without control characters")

// StationID is the opaque identity of a work station, as the station's own context names it. A session may
// carry one; it is accepted as given after its surrounding whitespace is trimmed, provided it is 1..64 bytes of
// valid UTF-8 without a control character, and this context never validates it against any other.
type StationID string

// NewStationID trims the input and refuses a blank id, one longer than 64 bytes, one that is not valid UTF-8 and
// one with a control character.
func NewStationID(v string) (StationID, error) {
	trimmed := strings.TrimSpace(v)
	if !validToken(trimmed, MaxStationIDLength) {
		return "", ErrInvalidStationID
	}
	return StationID(trimmed), nil
}

// String returns the id.
func (s StationID) String() string { return string(s) }

// Valid reports whether the id is already trimmed and satisfies the station id rule.
func (s StationID) Valid() bool { return validTrimmedToken(string(s), MaxStationIDLength) }
