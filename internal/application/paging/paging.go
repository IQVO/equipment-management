// Package paging holds the decisions every list makes the same way: how many rows a page holds, how a keyset
// position becomes an opaque cursor and back, and how a page that was read one row long is cut. It is pure, so
// the boundaries are tested and mutated here once.
package paging

import (
	"encoding/base64"
	"errors"
	"strings"
)

const (
	// DefaultLimit is the number of rows a page holds when the caller names none.
	DefaultLimit = 100
	// MaxLimit is the most rows a page may hold.
	MaxLimit = 500

	separator = "\x1f"
	version   = "1"
)

var (
	// ErrInvalidLimit is returned when a limit is negative or above MaxLimit.
	ErrInvalidLimit = errors.New("limit must be between 1 and 500")
	// ErrInvalidCursor is returned when a cursor is not one this package made for the same list.
	ErrInvalidCursor = errors.New("cursor is not valid for this list")
)

// Limit returns the page size for a requested limit: DefaultLimit for zero, the request itself when it is 1..MaxLimit,
// ErrInvalidLimit otherwise.
func Limit(requested int) (int, error) {
	if requested == 0 {
		return DefaultLimit, nil
	}
	if requested < 0 || requested > MaxLimit {
		return 0, ErrInvalidLimit
	}
	return requested, nil
}

// Encode makes the opaque cursor of a keyset position: its sort key parts, none empty and none holding a control
// character. The token is URL safe and carries a version so a later format is refused rather than misread.
func Encode(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(version + separator + strings.Join(parts, separator)))
}

// Decode returns the n parts of a cursor Encode made, or ErrInvalidCursor for anything else: another version, another
// number of parts, an empty part or a token that is not exactly what Encode writes.
func Decode(token string, n int) ([]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || n < 1 || base64.RawURLEncoding.EncodeToString(raw) != token {
		return nil, ErrInvalidCursor
	}
	fields := strings.Split(string(raw), separator)
	if len(fields) != n+1 || fields[0] != version {
		return nil, ErrInvalidCursor
	}
	parts := fields[1:]
	for _, p := range parts {
		if p == "" {
			return nil, ErrInvalidCursor
		}
	}
	return parts, nil
}

// Trim cuts rows that were read one longer than the page (limit+1, so a next page can be told) to the page, and says
// whether there were more rows than the page holds.
func Trim[T any](rows []T, limit int) (page []T, more bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}
