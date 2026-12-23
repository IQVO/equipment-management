package session

import (
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Snapshot is the persisted form of a Session. The ended fields are empty exactly while the session is ACTIVE;
// an empty StationID is no station.
type Snapshot struct {
	ID           string
	UnitID       string
	Site         string
	UnitCode     string
	TypeCode     string
	AssociateID  string
	StationID    string
	Capabilities []string
	Positions    int
	MaxLoadKg    int
	Status       string
	StartedAt    time.Time
	EndedAt      *time.Time
	EndedReason  string
	Version      int64
}

// Snapshot returns the persisted form of the session. Pending events are not part of it.
func (s *Session) Snapshot() Snapshot {
	snap := Snapshot{
		ID: s.id.String(), UnitID: s.unitID.String(), Site: s.site.String(), UnitCode: s.unitCode.String(), TypeCode: s.typeCode.String(),
		AssociateID: s.associate.String(), StationID: s.station.String(), Positions: s.limits.Positions, MaxLoadKg: s.limits.MaxLoadKg,
		Status: string(s.status), StartedAt: s.startedAt, EndedReason: string(s.endedReason), Version: int64(s.version),
	}
	for _, c := range s.capabilities {
		snap.Capabilities = append(snap.Capabilities, c.String())
	}
	if s.status == StatusEnded {
		ended := s.endedAt
		snap.EndedAt = &ended
	}
	return snap
}

// Restore rebuilds a session from its snapshot and re-checks every invariant: valid ids, grants that are valid,
// unique and hold equip:<type code>, limits in range, a version of 1 while active and 2 once ended, and for an
// ended session an end that is not before the start and a reason, for an active one neither. A broken invariant
// is ErrInvalidSnapshot, wrapping the cause when there is one. The restored session has no pending events.
func Restore(snap Snapshot) (*Session, error) {
	s := &Session{
		id: shared.SessionID(snap.ID), unitID: shared.UnitID(snap.UnitID), site: shared.SiteCode(snap.Site), unitCode: shared.UnitCode(snap.UnitCode),
		typeCode: shared.TypeCode(snap.TypeCode), associate: shared.AssociateID(snap.AssociateID), station: shared.StationID(snap.StationID),
		limits: Limits{Positions: snap.Positions, MaxLoadKg: snap.MaxLoadKg}, status: Status(snap.Status), startedAt: snap.StartedAt,
		endedReason: Reason(snap.EndedReason), version: shared.Version(snap.Version),
	}
	for _, c := range snap.Capabilities {
		s.capabilities = append(s.capabilities, shared.Capability(c))
	}
	if snap.EndedAt != nil {
		s.endedAt = *snap.EndedAt
		if s.endedAt.IsZero() {
			return nil, ErrInvalidSnapshot
		}
	}
	if err := s.validateShape(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSnapshot, err)
	}
	if !s.validLifecycle() || !s.validGrants() {
		return nil, ErrInvalidSnapshot
	}
	return s, nil
}

// validateShape checks the identity and the optional station.
func (s *Session) validateShape() error {
	if !s.id.Valid() {
		return shared.ErrInvalidSessionID
	}
	if !s.unitID.Valid() {
		return shared.ErrInvalidUnitID
	}
	if !s.site.Valid() {
		return shared.ErrInvalidSiteCode
	}
	if !s.unitCode.Valid() {
		return shared.ErrInvalidUnitCode
	}
	if !s.typeCode.Valid() {
		return shared.ErrInvalidTypeCode
	}
	if !s.associate.Valid() {
		return shared.ErrInvalidAssociateID
	}
	if s.station != "" && !s.station.Valid() {
		return shared.ErrInvalidStationID
	}
	return nil
}

// validLifecycle checks the fields that depend on the status: the session ends exactly once, not before it
// started, with a reason, and an active one has neither.
func (s *Session) validLifecycle() bool {
	if !s.status.Valid() || s.startedAt.IsZero() {
		return false
	}
	if s.status == StatusActive {
		return s.endedAt.IsZero() && s.endedReason == "" && s.version == 1
	}
	return !s.endedAt.IsZero() && !s.endedAt.Before(s.startedAt) && s.endedReason.Valid() && s.version == 2
}

// validGrants checks the snapshot of the type's grants and limits.
func (s *Session) validGrants() bool {
	if !(equipment.Limits{MaxLoadKg: s.limits.MaxLoadKg, Positions: s.limits.Positions}).Valid() {
		return false
	}
	seen := map[shared.Capability]bool{}
	for _, c := range s.capabilities {
		if !c.Valid() || seen[c] {
			return false
		}
		seen[c] = true
	}
	return seen[shared.EquipCapability(s.typeCode)]
}
