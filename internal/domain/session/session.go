package session

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Limits is the snapshot of the type's limits a session carries. A zero field is absent.
type Limits struct {
	// Positions is how many pallet or tote positions the unit carries.
	Positions int
	// MaxLoadKg is the rated load of the unit.
	MaxLoadKg int
}

// Session is one associate's use of one unit. It is ACTIVE until it ends, exactly once, and is immutable after
// that. The grants it carries are those the type had at sign-on, whatever the type says later.
type Session struct {
	id           shared.SessionID
	unitID       shared.UnitID
	site         shared.SiteCode
	unitCode     shared.UnitCode
	typeCode     shared.TypeCode
	associate    shared.AssociateID
	station      shared.StationID // empty when absent
	capabilities []shared.Capability
	limits       Limits
	status       Status
	startedAt    time.Time
	endedAt      time.Time // zero while ACTIVE
	endedReason  Reason    // empty while ACTIVE
	version      shared.Version
	events       []Event
}

// PullEvents returns the events raised since the last call and forgets them.
func (s *Session) PullEvents() []Event {
	events := s.events
	s.events = nil
	return events
}

// ExpiresAt is when the session reaches the cap max (the site's session cap).
func (s *Session) ExpiresAt(max time.Duration) time.Time { return s.startedAt.Add(max) }

// Due reports whether an active session has reached the cap at now: it started at least max ago. An ended
// session is never due.
func (s *Session) Due(now time.Time, max time.Duration) bool {
	return s.status == StatusActive && !s.ExpiresAt(max).After(now)
}

// ID returns the session id.
func (s *Session) ID() shared.SessionID { return s.id }

// UnitID returns the id of the unit.
func (s *Session) UnitID() shared.UnitID { return s.unitID }

// Site returns the site of the unit.
func (s *Session) Site() shared.SiteCode { return s.site }

// UnitCode returns the code of the unit.
func (s *Session) UnitCode() shared.UnitCode { return s.unitCode }

// TypeCode returns the code of the unit's type.
func (s *Session) TypeCode() shared.TypeCode { return s.typeCode }

// Associate returns the associate signed on. It is the id of the occupant of the station.
func (s *Session) Associate() shared.AssociateID { return s.associate }

// Station returns the station the associate signed on at, and whether there is one.
func (s *Session) Station() (shared.StationID, bool) { return s.station, s.station != "" }

// Capabilities returns a copy of the grants snapshotted at sign-on; they include equip:<type code>.
func (s *Session) Capabilities() []shared.Capability {
	return append([]shared.Capability(nil), s.capabilities...)
}

// Limits returns the snapshot of the type's limits.
func (s *Session) Limits() Limits { return s.limits }

// Status returns ACTIVE or ENDED.
func (s *Session) Status() Status { return s.status }

// Active reports whether the session has not ended.
func (s *Session) Active() bool { return s.status == StatusActive }

// StartedAt returns when the associate signed on.
func (s *Session) StartedAt() time.Time { return s.startedAt }

// EndedAt returns when the session ended, and whether it has.
func (s *Session) EndedAt() (time.Time, bool) { return s.endedAt, s.status == StatusEnded }

// EndedReason returns why the session ended, and whether it has.
func (s *Session) EndedReason() (Reason, bool) { return s.endedReason, s.status == StatusEnded }

// Version returns 1 while active and 2 once ended.
func (s *Session) Version() shared.Version { return s.version }

// unitStatusAfterSignOn is the status a unit has once a session is active on it.
const unitStatusAfterSignOn = equipment.StatusInUse
