package session

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// checkEnd validates ending the session at now for the reason. It reports whether the session has ended already,
// which is no error and leaves it as it is.
func (s *Session) checkEnd(now time.Time, reason Reason) (bool, error) {
	if !reason.Valid() {
		return false, ErrInvalidReason
	}
	if s.status == StatusEnded {
		return true, nil
	}
	if now.Before(s.startedAt) {
		return false, ErrEndedBeforeStarted
	}
	return false, nil
}

// end ends the session; the caller has checked it can. unitVersion is the version the unit has after the command, which
// the caller changed before ending the session (zero when the command touched no unit).
func (s *Session) end(now time.Time, reason Reason, unitVersion shared.Version) {
	s.status, s.endedAt, s.endedReason = StatusEnded, now, reason
	s.version = s.version.Next()
	s.events = append(s.events, SignedOff{
		SessionID: s.id, UnitID: s.unitID, Site: s.site, UnitCode: s.unitCode, TypeCode: s.typeCode, AssociateID: s.associate, StationID: s.station,
		EndedAt: now, Reason: reason, UnitStatus: reason.UnitStatusAfter(), Version: s.version, UnitVersion: unitVersion,
	})
}

// SignOff ends the session for a reason that leaves the unit available (every reason but UNIT_OUT_OF_SERVICE,
// which is ErrInvalidReason here: the unit leaves service through TakeOutOfService and ReportDefect) and makes the
// unit available again, which keeps its last pass. It raises SignedOff on the session and AvailabilityChanged on
// the unit. u must be the unit of the session (ErrUnitMismatch). A session that has ended already answers false
// and changes nothing, so a forced end that raced the operator is no error. A refusal changes nothing.
func (s *Session) SignOff(now time.Time, reason Reason, u *equipment.Unit) (bool, error) {
	if reason == ReasonUnitOutOfService {
		return false, ErrInvalidReason
	}
	if u == nil || u.ID() != s.unitID {
		return false, ErrUnitMismatch
	}
	if ended, err := s.checkEnd(now, reason); ended || err != nil {
		return false, err
	}
	if err := u.SignOff(now); err != nil {
		return false, err
	}
	s.end(now, reason, u.Version())
	return true, nil
}

// End ends an active session at now for the reason and raises SignedOff, without touching a unit. It reports
// whether it ended anything: ending a session that has ended already changes nothing, raises nothing and keeps
// the original reason. A reason that is not one of the six is ErrInvalidReason; an end before the start is
// ErrEndedBeforeStarted.
func (s *Session) End(now time.Time, reason Reason) (bool, error) {
	if ended, err := s.checkEnd(now, reason); ended || err != nil {
		return false, err
	}
	s.end(now, reason, 0)
	return true, nil
}

// TakeOutOfService takes a unit out of service for a reason a person may name. When the unit is in use, its
// active session ends first, with UNIT_OUT_OF_SERVICE, in the same step: a unit is never out of service with a
// session still active. active is the unit's ACTIVE session, nil for none; the unit being in use and there being
// one must agree (ErrInconsistentFacts). It reports whether a session ended. A refusal changes nothing.
func TakeOutOfService(now time.Time, u *equipment.Unit, active *Session, reason equipment.OutOfServiceReason) (bool, error) {
	return endAndMove(now, u, active, func() error { return u.TakeOutOfService(now, reason) })
}

// ReportDefect takes a unit in use out of service with the reason DEFECT_REPORTED, ending its active session first
// with UNIT_OUT_OF_SERVICE in the same step. It reports whether a session ended. A refusal changes nothing.
func ReportDefect(now time.Time, u *equipment.Unit, active *Session) (bool, error) {
	return endAndMove(now, u, active, func() error { return u.ReportDefect(now) })
}

// endAndMove ends the active session, if there is one, and moves the unit out of service with move. The checks
// that can fail come first and the unit's own refusal comes before the session changes, so nothing is half done.
func endAndMove(now time.Time, u *equipment.Unit, active *Session, move func() error) (bool, error) {
	if u == nil {
		return false, ErrUnitNotFound
	}
	live := active != nil && active.Active()
	if live != (u.Status() == equipment.StatusInUse) {
		return false, ErrInconsistentFacts
	}
	if live && active.unitID != u.ID() {
		return false, ErrUnitMismatch
	}
	if live && now.Before(active.startedAt) {
		return false, ErrEndedBeforeStarted
	}
	if err := move(); err != nil {
		return false, err
	}
	if live {
		active.end(now, ReasonUnitOutOfService, u.Version())
	}
	return live, nil
}
