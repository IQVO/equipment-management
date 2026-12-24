package equipment

import "time"

// RecordPass applies a passed pre-use inspection: the unit records the pass at now and is available. From
// AWAITING_INSPECTION that is a change of status (the version moves and AvailabilityChanged is raised); from
// AVAILABLE the status is the same, so the pass is refreshed and the version moves, but no availability event is
// raised, because that event is raised on every change of status and on no other. Every other status is
// ErrIllegalTransition: a unit in use, charging or out of service is not inspected.
func (u *Unit) RecordPass(now time.Time) error {
	switch u.status {
	case StatusAwaitingInspection:
		u.lastPass = now
		u.moveTo(now, StatusAvailable)
	case StatusAvailable:
		u.lastPass = now
		u.version = u.version.Next()
	default:
		return ErrIllegalTransition
	}
	return nil
}

// RecordFail applies a failed pre-use inspection: an available or awaiting unit goes out of service with the
// reason FAILED_INSPECTION and its pass is cleared, so it needs a new one after the repair. Every other status
// is ErrIllegalTransition.
func (u *Unit) RecordFail(now time.Time) error {
	if u.status != StatusAvailable && u.status != StatusAwaitingInspection {
		return ErrIllegalTransition
	}
	u.enterOutOfService(now, ReasonFailedInspection)
	return nil
}
