package usecases

import (
	"errors"
	"fmt"

	"github.com/claudioed/equipment-management/internal/application/ports"
)

var (
	// ErrTypeAlreadyDefined is returned when a type is defined with a code that has a type already: redefine it.
	ErrTypeAlreadyDefined = errors.New("a type with that code is already defined")
	// ErrTypeNotFound is returned when a unit is registered for a type that is not defined. It is a not-found too
	// (errors.Is matches ports.ErrNotFound), and retryable: the type may be defined later.
	ErrTypeNotFound = fmt.Errorf("the equipment type is not defined: %w", ports.ErrNotFound)
	// ErrUnknownTemplate is returned when a type pins a checklist version that is not published.
	ErrUnknownTemplate = errors.New("the checklist version the type pins is not published")
	// ErrUnitInUse is returned by a command that needs the unit not to be in use: an inspection, or taking the unit
	// out of service, which belongs to the session that holds it.
	ErrUnitInUse = errors.New("the unit is in use")
	// ErrUnitOutOfService is returned when a unit that is out of service is inspected: it is returned to service first.
	ErrUnitOutOfService = errors.New("the unit is out of service")
	// ErrUnitNotAvailable is returned when a unit that is charging is inspected.
	ErrUnitNotAvailable = errors.New("the unit is not available")
	// ErrInspectionNotRequired is returned when a unit of a type that requires no pre-use check is inspected.
	ErrInspectionNotRequired = errors.New("the unit's type requires no pre-use inspection")
	// ErrTemplateVersionStale is returned when an inspection answers a checklist version other than the one the
	// type pins: the client reads the checklist again.
	ErrTemplateVersionStale = errors.New("the checklist version is not the one the type pins")
	// ErrInvalidQuery is returned for a list query that is wrong: a limit outside 1..500, a cursor this service did
	// not make for the list, a class or status that does not exist. The cause is wrapped.
	ErrInvalidQuery = errors.New("the list query is invalid")
	// ErrInconsistentData is returned when what is stored contradicts itself: a unit whose type, or a type whose
	// pinned checklist, does not exist. It is a failure of this service, not of the request, and has no slug.
	ErrInconsistentData = errors.New("stored data contradicts itself")
	// ErrInvalidReasonCode is returned when a session is ended for a reason the command does not take: a person may
	// name OPERATOR or SUPERVISOR when signing off, the forced end takes SESSION_EXPIRED, LICENCE_REVOKED or
	// LICENCE_EXPIRED, and UNIT_OUT_OF_SERVICE belongs to taking the unit out of service.
	ErrInvalidReasonCode = errors.New("the session end reason is not one this command accepts")
	// ErrNoActiveSession is returned when a unit has no active session. It is a not-found too (errors.Is matches
	// ports.ErrNotFound) and retryable: someone may sign on.
	ErrNoActiveSession = fmt.Errorf("the unit has no active session: %w", ports.ErrNotFound)
)
