package equipment

import "time"

// TakeOutOfService takes an available, awaiting-inspection or charging unit out of service for a reason a
// person may name (REPAIR, DAMAGE, MAINTENANCE, OTHER; ErrInvalidReason otherwise). A unit already out of
// service is ErrAlreadyOutOfService and a unit in use is ErrIllegalTransition: a unit in use leaves through
// the commands that end its session first. The unit's last pass is cleared.
func (u *Unit) TakeOutOfService(now time.Time, reason OutOfServiceReason) error {
	if !reason.Commandable() {
		return ErrInvalidReason
	}
	switch u.status {
	case StatusOutOfService:
		return ErrAlreadyOutOfService
	case StatusAvailable, StatusAwaitingInspection, StatusCharging:
		u.enterOutOfService(now, reason)
		return nil
	}
	return ErrIllegalTransition
}

// enterOutOfService puts the unit out of service. The reason may be one a person cannot name: the
// inspection and the defect report use it with theirs.
func (u *Unit) enterOutOfService(now time.Time, reason OutOfServiceReason) {
	u.oos = OutOfService{Reason: reason, Since: now}
	u.lastPass = time.Time{}
	u.moveTo(now, StatusOutOfService)
}

// ReturnToService brings an out-of-service unit back: to AWAITING_INSPECTION when its type requires a check
// and the site's pre-use gate is on, to AVAILABLE otherwise. It clears the out-of-service record and the last
// pass. t must be the unit's own type (ErrTypeMismatch; ErrInvalidType for none). A unit that is not out of
// service is ErrNotOutOfService.
func (u *Unit) ReturnToService(now time.Time, t *Type, preUseGate bool) error {
	if t == nil {
		return ErrInvalidType
	}
	if t.Code() != u.typeCode {
		return ErrTypeMismatch
	}
	if u.status != StatusOutOfService {
		return ErrNotOutOfService
	}
	u.oos = OutOfService{}
	u.lastPass = time.Time{}
	to := StatusAvailable
	if t.AwaitsInspection(preUseGate) {
		to = StatusAwaitingInspection
	}
	u.moveTo(now, to)
	return nil
}

// StartCharging puts an available unit on its charger. A charging unit refuses sign-on.
func (u *Unit) StartCharging(now time.Time) error {
	if u.status != StatusAvailable {
		return ErrIllegalTransition
	}
	u.moveTo(now, StatusCharging)
	return nil
}

// EndCharging takes a charging unit off its charger and makes it available.
func (u *Unit) EndCharging(now time.Time) error {
	if u.status != StatusCharging {
		return ErrIllegalTransition
	}
	u.moveTo(now, StatusAvailable)
	return nil
}

// moveTo makes the status change: it raises the version and AvailabilityChanged, which carries the version and
// the status after the command and, while out of service, the reason.
func (u *Unit) moveTo(now time.Time, to Status) {
	previous := u.status
	u.status = to
	u.version = u.version.Next()
	u.events = append(u.events, AvailabilityChanged{
		UnitID: u.id, Site: u.site, UnitCode: u.code, TypeCode: u.typeCode, Status: to, PreviousStatus: previous, Reason: u.oos.Reason,
		Version: u.version, OccurredAt: now,
	})
}
