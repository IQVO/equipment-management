package licence

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Verdict is what the copy says about whether an associate holds a licence at an instant.
type Verdict string

const (
	// Valid is a licence that is granted, started and not over.
	Valid Verdict = "VALID"
	// Missing is no licence at all: no row, or one that was revoked.
	Missing Verdict = "MISSING"
	// Expired is a licence whose end is at or before the instant.
	Expired Verdict = "EXPIRED"
	// NotYetValid is a licence whose start is after the instant.
	NotYetValid Verdict = "NOT_YET_VALID"
)

// Standing is the copy of one qualification of one associate: its validity window, whether it was revoked, and
// the version of the event it came from. A revoked standing keeps no window: whatever it held is gone, so a
// revoke that arrived first and one that arrived after the grant leave the same standing.
type Standing struct {
	associate     shared.AssociateID
	qualification shared.QualificationName
	validFrom     time.Time // zero while revoked
	validUntil    time.Time // zero when open-ended or revoked
	revoked       bool
	revokedAt     time.Time // zero unless revoked
	version       shared.Version
}

// Decide says whether the associate holds the licence at now. No row (nil) or a revoked row is Missing; a start
// after now is NotYetValid; an end at or before now is Expired.
func Decide(s *Standing, now time.Time) Verdict {
	switch {
	case s == nil || s.revoked:
		return Missing
	case s.validFrom.After(now):
		return NotYetValid
	case !s.validUntil.IsZero() && !s.validUntil.After(now):
		return Expired
	}
	return Valid
}

// Associate returns the associate the standing belongs to.
func (s *Standing) Associate() shared.AssociateID { return s.associate }

// Qualification returns the name of the qualification.
func (s *Standing) Qualification() shared.QualificationName { return s.qualification }

// ValidFrom returns when the licence starts; the zero time while revoked.
func (s *Standing) ValidFrom() time.Time { return s.validFrom }

// ValidUntil returns when the licence ends, and whether it has an end.
func (s *Standing) ValidUntil() (time.Time, bool) { return s.validUntil, !s.validUntil.IsZero() }

// Revoked reports whether the licence was revoked.
func (s *Standing) Revoked() bool { return s.revoked }

// RevokedAt returns when the revoke took effect, and whether the standing is revoked.
func (s *Standing) RevokedAt() (time.Time, bool) { return s.revokedAt, s.revoked }

// Version returns the version of the event the standing came from.
func (s *Standing) Version() shared.Version { return s.version }
