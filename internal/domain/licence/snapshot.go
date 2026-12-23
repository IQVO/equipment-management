package licence

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// StandingSnapshot is the persisted form of a Standing. A revoked standing holds no window; a grant holds no
// revoked-at.
type StandingSnapshot struct {
	Associate     string
	Qualification string
	ValidFrom     time.Time
	ValidUntil    *time.Time
	Revoked       bool
	RevokedAt     *time.Time
	Version       int64
}

// Snapshot returns the persisted form of the standing.
func (s *Standing) Snapshot() StandingSnapshot {
	snap := StandingSnapshot{
		Associate: s.associate.String(), Qualification: s.qualification.String(), ValidFrom: s.validFrom, Revoked: s.revoked, Version: int64(s.version),
	}
	if !s.validUntil.IsZero() {
		until := s.validUntil
		snap.ValidUntil = &until
	}
	if s.revoked {
		at := s.revokedAt
		snap.RevokedAt = &at
	}
	return snap
}

// Restore rebuilds a standing from its snapshot and re-checks every invariant; a broken one is ErrInvalidSnapshot.
func Restore(snap StandingSnapshot) (*Standing, error) {
	s := &Standing{
		associate: shared.AssociateID(snap.Associate), qualification: shared.QualificationName(snap.Qualification),
		validFrom: utc(snap.ValidFrom), revoked: snap.Revoked, version: shared.Version(snap.Version),
	}
	if snap.ValidUntil != nil {
		s.validUntil = utc(*snap.ValidUntil)
		if s.validUntil.IsZero() {
			return nil, ErrInvalidSnapshot
		}
	}
	if snap.RevokedAt != nil {
		s.revokedAt = utc(*snap.RevokedAt)
		if s.revokedAt.IsZero() {
			return nil, ErrInvalidSnapshot
		}
	}
	if !validKey(s.associate, s.qualification) || s.version < 1 || !s.validShape() {
		return nil, ErrInvalidSnapshot
	}
	return s, nil
}

// validShape checks the fields that depend on whether the standing is revoked.
func (s *Standing) validShape() bool {
	if s.revoked {
		return !s.revokedAt.IsZero() && s.validFrom.IsZero() && s.validUntil.IsZero()
	}
	return s.revokedAt.IsZero() && !s.validFrom.IsZero() && (s.validUntil.IsZero() || s.validUntil.After(s.validFrom))
}
