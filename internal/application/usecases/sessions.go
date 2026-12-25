package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// SignOn signs an associate on to a unit, in ONE unit of work, taking the locks in the order of ADR 0004: the unit
// and its type and the site's policy are read plain, the associate's licence row is locked for share (only when the
// site checks licences and the type names one), then the unit is locked for update; the store's two active-session
// rules police the insert. The refusals are the design's, in its order (session.Decide); a malformed associate or
// station is refused before a unit of work opens.
//
// An associate who is signed on to the unit already gets that session back with Created false, no event and no
// change, whatever the key. A new session raises SignedOn and then the unit's AvailabilityChanged. A refusal saves
// nothing, appends nothing and mints no session id. A sign-on that lost a race to the store's rules is answered as
// the refusal it would have been had it come second: ErrUnitInUse or ErrAssociateAlreadySignedOn.
func (s *Service) SignOn(ctx context.Context, in SignOnInput) (out views.SignedOnView, err error) {
	defer func() { s.countSignOn(ctx, out.Created, err) }()
	associate, err := shared.NewAssociateID(in.AssociateID)
	if err != nil {
		return views.SignedOnView{}, err
	}
	var station shared.StationID
	if in.StationID != "" {
		if station, err = shared.NewStationID(in.StationID); err != nil {
			return views.SignedOnView{}, err
		}
	}
	st, uc, err := unitKey(in.Site, in.UnitCode)
	if err != nil {
		return views.SignedOnView{}, err
	}
	err = s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		facts, err := s.signOnFacts(ctx, st, uc, associate, station)
		if err != nil {
			return err
		}
		out, err = s.signOn(ctx, now, facts)
		return err
	})
	if err != nil {
		return views.SignedOnView{}, err
	}
	return out, nil
}

func (s *Service) countSignOn(ctx context.Context, created bool, err error) {
	if s.d.Metrics == nil {
		return
	}
	outcome, reason := outcomeAccepted, ""
	switch {
	case err != nil:
		outcome, reason = refusal(err)
	case !created:
		outcome = outcomeUnchanged
	}
	s.d.Metrics.SignOn(ctx, outcome, reason)
}

// signOnFacts reads what the decision needs in the lock order: unit, type and policy plain, the licence row for
// share, the unit for update, then the active sessions.
func (s *Service) signOnFacts(ctx context.Context, st shared.SiteCode, uc shared.UnitCode, associate shared.AssociateID, station shared.StationID) (session.SignOnFacts, error) {
	u, err := s.d.Units.GetByKey(ctx, st, uc)
	if err != nil {
		return session.SignOnFacts{}, notFound(err, unitWhat(st, uc))
	}
	ty, err := s.d.Types.Get(ctx, u.TypeCode())
	if err != nil {
		return session.SignOnFacts{}, fmt.Errorf("%w: the type of unit %s: %w", ErrInconsistentData, uc, err)
	}
	pol, err := s.policyOf(ctx, st)
	if err != nil {
		return session.SignOnFacts{}, err
	}
	var lic *licence.Standing
	if pol.LicenceCheck() && ty.Licence() != "" {
		if lic, err = optional(s.d.Licences.GetForShare(ctx, associate, ty.Licence())); err != nil {
			return session.SignOnFacts{}, err
		}
	}
	if u, err = s.d.Units.GetForUpdate(ctx, u.ID()); err != nil {
		return session.SignOnFacts{}, notFound(err, unitWhat(st, uc))
	}
	onUnit, err := optional(s.d.Sessions.ActiveByUnit(ctx, u.ID()))
	if err != nil {
		return session.SignOnFacts{}, err
	}
	ofAssociate, err := optional(s.d.Sessions.ActiveByAssociate(ctx, associate))
	if err != nil {
		return session.SignOnFacts{}, err
	}
	return session.SignOnFacts{Unit: u, Type: ty, Policy: pol, Associate: associate, Station: station, OnUnit: onUnit, OfAssociate: ofAssociate, Licence: lic}, nil
}

// optional turns a miss into no value: the row a port may not have.
func optional[T any](v *T, err error) (*T, error) {
	if errors.Is(err, ports.ErrNotFound) {
		return nil, nil
	}
	return v, err
}

// signOn decides, and when the sign-on is new stores the session and the unit and appends the events.
func (s *Service) signOn(ctx context.Context, now time.Time, f session.SignOnFacts) (views.SignedOnView, error) {
	d, err := session.Decide(now, f)
	if err != nil {
		return views.SignedOnView{}, err
	}
	if d.AlreadySignedOn() {
		return views.SignedOnView{Session: toSessionView(d.Existing)}, nil
	}
	loaded := int64(f.Unit.Version())
	sess, _, err := session.SignOn(now, s.d.Ids.NewSessionID(), f)
	if err != nil {
		return views.SignedOnView{}, err
	}
	if err := s.d.Sessions.Save(ctx, sess, 0); err != nil {
		return views.SignedOnView{}, racedSignOn(err)
	}
	if err := s.d.Units.Save(ctx, f.Unit, loaded); err != nil {
		return views.SignedOnView{}, err
	}
	if err := s.appendBoth(ctx, sess, f.Unit); err != nil {
		return views.SignedOnView{}, err
	}
	return views.SignedOnView{Session: toSessionView(sess), Created: true}, nil
}

// racedSignOn gives the store's two active-session rules the refusals of the sign-on they stand for: another
// sign-on committed first, so this one is the second.
func racedSignOn(err error) error {
	switch {
	case errors.Is(err, repository.ErrUnitHasActiveSession):
		return fmt.Errorf("%w: %w", session.ErrUnitInUse, err)
	case errors.Is(err, repository.ErrAssociateHasActiveSession):
		return fmt.Errorf("%w: %w", session.ErrAssociateAlreadySignedOn, err)
	}
	return err
}

// appendBoth appends the events the session raised and then those the unit raised: the order of ADR 0004.
func (s *Service) appendBoth(ctx context.Context, sess *session.Session, u *equipment.Unit) error {
	return s.d.Events.Append(ctx, append(eventsOf(sess.PullEvents()), eventsOf(u.PullEvents())...)...)
}
