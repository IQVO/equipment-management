package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// SignOff ends a session at the associate's or a supervisor's word and makes the unit available again; the unit keeps
// its last pass. The reason is OPERATOR (the default) or SUPERVISOR, anything else is ErrInvalidReasonCode before a
// unit of work opens. A session that has ended already is answered as it is stored, with its first reason, and
// raises nothing: a forced end that raced the operator is no error. It raises SignedOff and then the unit's
// AvailabilityChanged. The unit is locked before the session, which is read again under the lock.
func (s *Service) SignOff(ctx context.Context, id, reason string) (views.SessionView, error) {
	r := session.Reason(reason)
	if reason == "" {
		r = session.ReasonOperator
	}
	if !r.ByPerson() {
		return views.SessionView{}, fmt.Errorf("%w: %q is not OPERATOR or SUPERVISOR", ErrInvalidReasonCode, reason)
	}
	return s.endByID(ctx, id, r)
}

// EndSession ends a session for a reason the system names: SESSION_EXPIRED, LICENCE_REVOKED or LICENCE_EXPIRED
// (ErrInvalidReasonCode for any other), with the effects and the answer of SignOff.
func (s *Service) EndSession(ctx context.Context, id, reason string) (views.SessionView, error) {
	r := session.Reason(reason)
	if r != session.ReasonSessionExpired && r != session.ReasonLicenceRevoked && r != session.ReasonLicenceExpired {
		return views.SessionView{}, fmt.Errorf("%w: %q is not SESSION_EXPIRED, LICENCE_REVOKED or LICENCE_EXPIRED", ErrInvalidReasonCode, reason)
	}
	return s.endByID(ctx, id, r)
}

func (s *Service) endByID(ctx context.Context, id string, r session.Reason) (views.SessionView, error) {
	sid, err := shared.NewSessionID(id)
	if err != nil {
		return views.SessionView{}, err
	}
	var out views.SessionView
	err = s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		sess, err := s.d.Sessions.Get(ctx, sid)
		if err != nil {
			return notFound(err, "session "+sid.String())
		}
		ended, _, err := s.endUnderLock(ctx, now, sess, r, nil)
		if err != nil {
			return err
		}
		out = toSessionView(ended)
		return nil
	})
	if err != nil {
		return views.SessionView{}, err
	}
	return out, nil
}

// endUnderLock ends the session for the reason in the lock order of ADR 0004: the unit of the session for update,
// then the session for update and read again, because it may have ended since it was read. still, when set, is
// asked of the session read under the lock and answers whether it should end after all (the sweep asks whether it is
// still due). It returns the session as it is after, and whether it ended now; an ended session raises nothing.
func (s *Service) endUnderLock(ctx context.Context, now time.Time, read *session.Session, r session.Reason, still func(*session.Session) bool) (*session.Session, bool, error) {
	u, err := s.d.Units.GetForUpdate(ctx, read.UnitID())
	if err != nil {
		return nil, false, fmt.Errorf("%w: the unit of session %s: %w", ErrInconsistentData, read.ID(), err)
	}
	sess, err := s.d.Sessions.GetForUpdate(ctx, read.ID())
	if err != nil {
		return nil, false, notFound(err, "session "+read.ID().String())
	}
	if still != nil && !still(sess) {
		return sess, false, nil
	}
	loadedSession, loadedUnit := int64(sess.Version()), int64(u.Version())
	ended, err := sess.SignOff(now, r, u)
	if err != nil || !ended {
		return sess, false, err
	}
	if err := s.d.Sessions.Save(ctx, sess, loadedSession); err != nil {
		return nil, false, err
	}
	if err := s.d.Units.Save(ctx, u, loadedUnit); err != nil {
		return nil, false, err
	}
	return sess, true, s.appendBoth(ctx, sess, u)
}

// leaveService takes a unit out of service through the session package, so a unit in use never leaves service with
// its session open: the unit is locked, and when it is in use its active session too, then move runs and the ended
// session, if there was one, is saved with the unit and both sets of events appended, the session's first.
func (s *Service) leaveService(ctx context.Context, site, code string, move func(now time.Time, u *equipment.Unit, active *session.Session) (bool, error)) (views.UnitView, error) {
	st, uc, err := unitKey(site, code)
	if err != nil {
		return views.UnitView{}, err
	}
	var out views.UnitView
	err = s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		u, err := s.d.Units.GetByKeyForUpdate(ctx, st, uc)
		if err != nil {
			return notFound(err, unitWhat(st, uc))
		}
		active, err := s.activeSessionLocked(ctx, u)
		if err != nil {
			return err
		}
		pol, err := s.policyOf(ctx, st)
		if err != nil {
			return err
		}
		loadedUnit, loadedSession := int64(u.Version()), int64(0)
		if active != nil {
			loadedSession = int64(active.Version())
		}
		ended, err := move(now, u, active)
		if err != nil {
			return err
		}
		out = toUnitView(u, pol.InspectionValidityHours())
		return s.saveLeft(ctx, u, active, loadedUnit, loadedSession, ended)
	})
	if err != nil {
		return views.UnitView{}, err
	}
	return out, nil
}

// activeSessionLocked returns the active session of a unit that is in use, locked after the unit; nil for a unit
// that is not in use. A unit in use that has none is left to the session package to refuse as inconsistent.
func (s *Service) activeSessionLocked(ctx context.Context, u *equipment.Unit) (*session.Session, error) {
	if u.Status() != equipment.StatusInUse {
		return nil, nil
	}
	return optional(s.d.Sessions.ActiveByUnitForUpdate(ctx, u.ID()))
}

// saveLeft saves what taking a unit out of service changed and appends the events: the ended session's first.
func (s *Service) saveLeft(ctx context.Context, u *equipment.Unit, active *session.Session, loadedUnit, loadedSession int64, ended bool) error {
	if ended {
		if err := s.d.Sessions.Save(ctx, active, loadedSession); err != nil {
			return err
		}
	}
	if err := s.d.Units.Save(ctx, u, loadedUnit); err != nil {
		return err
	}
	if !ended {
		return s.d.Events.Append(ctx, eventsOf(u.PullEvents())...)
	}
	return s.appendBoth(ctx, active, u)
}

// ReportDefect takes a unit in use out of service for DEFECT_REPORTED and ends its session with UNIT_OUT_OF_SERVICE,
// in one unit of work: SignedOff, then AvailabilityChanged. A unit that is not in use is
// equipment.ErrIllegalTransition.
func (s *Service) ReportDefect(ctx context.Context, site, code string) (views.UnitView, error) {
	return s.leaveService(ctx, site, code, session.ReportDefect)
}
