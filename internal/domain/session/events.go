package session

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Event is a domain event raised by a Session.
type Event interface {
	// EventName returns the past-tense name of the event.
	EventName() string
}

// SignedOn is raised when an associate signs on to a unit. A consumer keys on the unit id; the associate id is
// the id of the occupant of the station; the capabilities are the snapshot of the type's grants and always hold
// equip:<type code>.
type SignedOn struct {
	SessionID   shared.SessionID
	UnitID      shared.UnitID
	Site        shared.SiteCode
	UnitCode    shared.UnitCode
	TypeCode    shared.TypeCode
	AssociateID shared.AssociateID
	// StationID is empty when the sign-on named no station.
	StationID    shared.StationID
	Capabilities []shared.Capability
	Limits       Limits
	StartedAt    time.Time
	// LicenceChecked is true when the policy was on and the associate's licence passed.
	LicenceChecked bool
	// InspectionChecked is true when the gate was on and the unit's pass was fresh.
	InspectionChecked bool
	// UnitStatus is the status of the unit after the command: IN_USE.
	UnitStatus equipment.Status
	// Version is the version of the session: 1.
	Version shared.Version
	// UnitVersion is the version the unit has after the command that started the session, the one the unit's own
	// event carries: events are keyed by the unit, and a consumer orders them by this number.
	UnitVersion shared.Version
}

// EventName returns "SignedOn".
func (SignedOn) EventName() string { return "SignedOn" }

// SignedOff is raised when a session ends, whatever the reason. UnitStatus is the status the unit has after the
// command: out of service when that is why the session ended, available otherwise.
type SignedOff struct {
	SessionID   shared.SessionID
	UnitID      shared.UnitID
	Site        shared.SiteCode
	UnitCode    shared.UnitCode
	TypeCode    shared.TypeCode
	AssociateID shared.AssociateID
	// StationID is empty when the sign-on named no station.
	StationID  shared.StationID
	EndedAt    time.Time
	Reason     Reason
	UnitStatus equipment.Status
	// Version is the version of the session: 2.
	Version shared.Version
	// UnitVersion is the version the unit has after the command that ended the session, the one the unit's own event
	// carries. It is zero for an end that touched no unit (Session.End).
	UnitVersion shared.Version
}

// EventName returns "SignedOff".
func (SignedOff) EventName() string { return "SignedOff" }
