package equipment

import "time"

// SignOn puts an available unit in use. A unit awaiting its first pass since registration or since it left
// service is signed on only while the site's pre-use gate is off: with the gate on the freshness of the last pass
// decides, and an awaiting unit has none. Every other status is ErrIllegalTransition. A pass the unit holds is
// kept.
func (u *Unit) SignOn(now time.Time, preUseGate bool) error {
	if u.status == StatusAvailable || (u.status == StatusAwaitingInspection && !preUseGate) {
		u.moveTo(now, StatusInUse)
		return nil
	}
	return ErrIllegalTransition
}

// SignOff makes a unit in use available again. Signing off does not void a pass: the unit keeps its last pass.
// Every other status is ErrIllegalTransition.
func (u *Unit) SignOff(now time.Time) error {
	if u.status != StatusInUse {
		return ErrIllegalTransition
	}
	u.moveTo(now, StatusAvailable)
	return nil
}

// ReportDefect takes a unit in use out of service with the reason DEFECT_REPORTED. The caller ends the unit's
// session first, in the same unit of work. Every other status is ErrIllegalTransition. The unit's last pass is
// cleared.
func (u *Unit) ReportDefect(now time.Time) error {
	if u.status != StatusInUse {
		return ErrIllegalTransition
	}
	u.enterOutOfService(now, ReasonDefectReported)
	return nil
}
