package session

import (
	"errors"
	"fmt"
	"time"
)

// The sign-on refusals. Each one depends on state that can change and nothing commits on a refusal, so the caller
// may retry. They are listed in the order Decide tries them.
var (
	// ErrUnitNotFound is returned when there is no such unit.
	ErrUnitNotFound = errors.New("no such equipment unit")
	// ErrUnitOutOfService is returned when the unit is out of service.
	ErrUnitOutOfService = errors.New("the unit is out of service")
	// ErrUnitInUse is returned when the unit is in use by another associate.
	ErrUnitInUse = errors.New("the unit is in use by another associate")
	// ErrUnitNotAvailable is returned when the unit is on its charger.
	ErrUnitNotAvailable = errors.New("the unit is not available")
	// ErrInspectionRequired is returned when the site's pre-use gate is on and the unit has no fresh pass. The
	// error returned is an *InspectionRequired that says until when the last pass held, if there is one.
	ErrInspectionRequired = errors.New("a fresh pre-use inspection is required")
	// ErrAssociateAlreadySignedOn is returned when the associate has an active session on another unit.
	ErrAssociateAlreadySignedOn = errors.New("the associate is already signed on to another unit")
	// ErrLicenceMissing is returned when the associate has no licence for the type, or it was revoked.
	ErrLicenceMissing = errors.New("the associate holds no licence for the type")
	// ErrLicenceExpired is returned when the associate's licence for the type has expired.
	ErrLicenceExpired = errors.New("the associate's licence for the type has expired")
	// ErrLicenceNotYetValid is returned when the associate's licence for the type starts later.
	ErrLicenceNotYetValid = errors.New("the associate's licence for the type is not valid yet")
)

var (
	// ErrInconsistentFacts is returned when what the caller read does not fit together: a unit in use with no
	// active session, a session of another unit, a licence of another associate. It is a bug or a stale read, not
	// a refusal, and nothing is changed.
	ErrInconsistentFacts = errors.New("the facts of the command contradict each other")
	// ErrInvalidReason is returned when a reason is not one of the six or is not one this command accepts.
	ErrInvalidReason = errors.New("session end reason is invalid for this command")
	// ErrEndedBeforeStarted is returned when a session would end before it started.
	ErrEndedBeforeStarted = errors.New("a session cannot end before it started")
	// ErrUnitMismatch is returned when a command is given the unit of another session.
	ErrUnitMismatch = errors.New("the unit is not the unit of the session")
	// ErrInvalidSnapshot is returned when a stored session breaks an invariant; the cause is wrapped when there is one.
	ErrInvalidSnapshot = errors.New("stored session breaks an invariant")
)

// InspectionRequired is the refusal ErrInspectionRequired with what the caller needs to explain it: whether the
// unit has a pass at all and, if so, the instant it stopped being fresh.
type InspectionRequired struct {
	// HasPass is true when the unit has a last pass that is stale.
	HasPass bool
	// ValidUntil is when that pass stopped being fresh; the zero time when there is no pass.
	ValidUntil time.Time
}

// Error says that a fresh inspection is required, and until when the last pass held.
func (e *InspectionRequired) Error() string {
	if e.HasPass {
		return fmt.Sprintf("%s: the last pass held until %s", ErrInspectionRequired, e.ValidUntil.Format(time.RFC3339))
	}
	return ErrInspectionRequired.Error()
}

// Is matches ErrInspectionRequired.
func (e *InspectionRequired) Is(target error) bool { return target == ErrInspectionRequired }
