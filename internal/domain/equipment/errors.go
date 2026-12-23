package equipment

import "errors"

var (
	// ErrInvalidType is returned when a type definition breaks an invariant: the class, the name, the licence,
	// the pre-use check, the checklist pair or the identity.
	ErrInvalidType = errors.New("equipment type is invalid")
	// ErrInvalidCapabilities is returned when a type's grants are malformed, more than eight, or an equip:
	// capability of another type.
	ErrInvalidCapabilities = errors.New("equipment type capabilities are invalid")
	// ErrInvalidLimits is returned when a limit is outside its range.
	ErrInvalidLimits = errors.New("equipment type limits are invalid")
	// ErrNoChange is returned when a redefinition leaves the type as it is.
	ErrNoChange = errors.New("the type is already defined that way")
	// ErrTypeHasUnits is returned when a redefinition changes the class of a type that has units.
	ErrTypeHasUnits = errors.New("the class of a type with units cannot change")
	// ErrTypeMismatch is returned when a command is given the type of another unit.
	ErrTypeMismatch = errors.New("the type is not the type of the unit")
	// ErrInvalidReason is returned when an out-of-service reason is unknown or is one a person may not name.
	ErrInvalidReason = errors.New("out-of-service reason must be REPAIR, DAMAGE, MAINTENANCE or OTHER")
	// ErrIllegalTransition is returned when a command is not a transition of the status machine from the
	// unit's current status.
	ErrIllegalTransition = errors.New("the unit's status does not allow that command")
	// ErrAlreadyOutOfService is an illegal transition: the unit is out of service already.
	ErrAlreadyOutOfService = illegal("the unit is already out of service")
	// ErrNotOutOfService is an illegal transition: the unit is not out of service.
	ErrNotOutOfService = illegal("the unit is not out of service")
	// ErrInvalidSnapshot is returned when a stored type or unit breaks an invariant; the cause is wrapped
	// when there is one.
	ErrInvalidSnapshot = errors.New("stored record breaks an invariant")
)

// illegalTransition is an illegal transition with its own message: errors.Is matches both it and ErrIllegalTransition.
type illegalTransition struct{ msg string }

func illegal(msg string) error { return illegalTransition{msg} }

func (e illegalTransition) Error() string { return e.msg }

func (illegalTransition) Is(target error) bool { return target == ErrIllegalTransition }
