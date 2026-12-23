package equipment

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Event is a domain event raised by a Type or a Unit.
type Event interface {
	// EventName returns the past-tense name of the event.
	EventName() string
}

// TypeDefined is raised when a type is defined and again after every effective redefinition. It carries the
// full current definition: a consumer keeps the highest Version.
type TypeDefined struct {
	Code                shared.TypeCode
	Name                string
	Class               Class
	Capabilities        []shared.Capability
	Limits              Limits
	Licence             shared.QualificationName
	RequiresPreUseCheck bool
	Checklist           Checklist
	Version             shared.Version
	OccurredAt          time.Time
}

// EventName returns "TypeDefined".
func (TypeDefined) EventName() string { return "TypeDefined" }

// UnitRegistered is raised when a unit is registered. Status is the status after the command.
type UnitRegistered struct {
	UnitID     shared.UnitID
	Site       shared.SiteCode
	UnitCode   shared.UnitCode
	TypeCode   shared.TypeCode
	Status     Status
	Version    shared.Version
	OccurredAt time.Time
}

// EventName returns "UnitRegistered".
func (UnitRegistered) EventName() string { return "UnitRegistered" }

// AvailabilityChanged is raised on every status change of a unit. Status is the status after the command and
// Version the unit's version after it; Reason is set exactly when Status is OUT_OF_SERVICE.
type AvailabilityChanged struct {
	UnitID         shared.UnitID
	Site           shared.SiteCode
	UnitCode       shared.UnitCode
	TypeCode       shared.TypeCode
	Status         Status
	PreviousStatus Status
	Reason         OutOfServiceReason
	Version        shared.Version
	OccurredAt     time.Time
}

// EventName returns "AvailabilityChanged".
func (AvailabilityChanged) EventName() string { return "AvailabilityChanged" }
