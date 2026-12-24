package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// ApplyLicenceGrant folds a grant of a qualification into the local copy: the highest version wins, an equal or lower
// one is ignored, and a grant of a higher version after a revoke grants again (ADR 0006). It is idempotent and
// order-insensitive. The outcome is APPLIED, STALE_IGNORED or TOMBSTONED; an event the domain refuses is
// licence.ErrInvalidEvent before a unit of work opens.
//
// When the event changed the copy, it is recorded as the feed's last delivery (which lifts the guard on turning the
// licence check on), and the associate's active session ends in the same unit of work if the site checks licences,
// the unit's type names this qualification and the copy now says the associate may not use it: LICENCE_REVOKED for a
// copy that is revoked or not yet valid, LICENCE_EXPIRED for one that ran out. The locks are taken in the order of
// ADR 0004: the licence row, then the unit, then the session.
func (s *Service) ApplyLicenceGrant(ctx context.Context, in GrantInput) (views.LicenceAppliedView, error) {
	a, q, err := licenceKey(in.AssociateID, in.Qualification)
	if err != nil {
		return views.LicenceAppliedView{}, err
	}
	return s.applyLicence(ctx, a, q, licence.Granted{
		Associate: a, Qualification: q, ValidFrom: in.ValidFrom, ValidUntil: in.ValidUntil, Version: shared.Version(in.Version),
	})
}

// ApplyLicenceRevoke folds a revoke into the local copy, with the rules and the effects of ApplyLicenceGrant. A revoke
// of a key never seen is a TOMBSTONED row that a grant of a lower version cannot lift.
func (s *Service) ApplyLicenceRevoke(ctx context.Context, in RevokeInput) (views.LicenceAppliedView, error) {
	a, q, err := licenceKey(in.AssociateID, in.Qualification)
	if err != nil {
		return views.LicenceAppliedView{}, err
	}
	return s.applyLicence(ctx, a, q, licence.Revoked{Associate: a, Qualification: q, At: in.At, Version: shared.Version(in.Version)})
}

// licenceKey parses the key of an event; a malformed one is an invalid event.
func licenceKey(associate, qualification string) (shared.AssociateID, shared.QualificationName, error) {
	a, err := shared.NewAssociateID(associate)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", licence.ErrInvalidEvent, err)
	}
	q, err := shared.NewQualificationName(qualification)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", licence.ErrInvalidEvent, err)
	}
	return a, q, nil
}

func (s *Service) applyLicence(ctx context.Context, a shared.AssociateID, q shared.QualificationName, ev licence.Event) (views.LicenceAppliedView, error) {
	if _, _, err := licence.Apply(nil, ev); err != nil { // an event the domain refuses never opens a unit of work
		return views.LicenceAppliedView{}, err
	}
	var out views.LicenceAppliedView
	err := s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		cur, err := optional(s.d.Licences.GetForUpdate(ctx, a, q))
		if err != nil {
			return err
		}
		next, outcome, err := licence.Apply(cur, ev)
		if err != nil {
			return err
		}
		out.Outcome = string(outcome)
		if outcome == licence.StaleIgnored {
			return nil
		}
		loaded := int64(0)
		if cur != nil {
			loaded = int64(cur.Version())
		}
		if err := s.d.Licences.Save(ctx, &next, loaded); err != nil {
			return err
		}
		if err := s.d.Feed.RecordApplied(ctx, now); err != nil {
			return err
		}
		out.EndedSessionID, err = s.endSessionBrokenBy(ctx, now, &next)
		return err
	})
	if err != nil {
		return views.LicenceAppliedView{}, err
	}
	return out, nil
}

// endSessionBrokenBy ends the active session of the standing's associate when the standing no longer lets them use
// the unit they are on, and returns its id ("" when nothing ended). The session is read plain to learn its unit; the
// unit and the session are then locked and the session read again, in the order of ADR 0004.
func (s *Service) endSessionBrokenBy(ctx context.Context, now time.Time, st *licence.Standing) (string, error) {
	read, err := optional(s.d.Sessions.ActiveByAssociate(ctx, st.Associate()))
	if err != nil || read == nil {
		return "", err
	}
	ty, err := s.d.Types.Get(ctx, read.TypeCode())
	if err != nil {
		return "", fmt.Errorf("%w: the type of session %s: %w", ErrInconsistentData, read.ID(), err)
	}
	pol, err := s.policyOf(ctx, read.Site())
	if err != nil {
		return "", err
	}
	reason, ends := session.LicenceEnds(now, ty, pol, st)
	if !ends {
		return "", nil
	}
	sess, ended, err := s.endUnderLock(ctx, now, read, reason, nil)
	if err != nil || !ended {
		return "", err
	}
	return sess.ID().String(), nil
}
