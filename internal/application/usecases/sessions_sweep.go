package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// SweepSessions ends the active sessions that reached their site's cap with SESSION_EXPIRED: a forgotten sign-off
// would otherwise hold its unit for ever. One pass looks at no more than limit candidates (0 is the default of 100,
// above 500 or below 0 is ErrInvalidQuery), site by site in ascending order and the oldest first within a site, each
// against its own site's policy.
//
// A candidate is chosen without a lock and ended in a unit of work of its own: the unit and the session are locked,
// the session is read again, and it ends only if it is still active and still due, so a second replica, or a
// sign-off that got there first, finds nothing to do. The sessions end at the instant their unit of work ran, and
// raise SignedOff and then the unit's AvailabilityChanged. A candidate that fails is counted and does not stop the
// pass; the errors of all of them come back joined, with the counts of what did end.
func (s *Service) SweepSessions(ctx context.Context, limit int) (views.SweepView, error) {
	budget, err := paging.Limit(limit)
	if err != nil {
		return views.SweepView{}, invalidQuery(err)
	}
	sites, err := s.d.Sessions.ActiveSites(ctx)
	if err != nil {
		return views.SweepView{}, err
	}
	var out views.SweepView
	var failures []error
	for _, site := range sites {
		if budget == 0 {
			break
		}
		cands, err := s.dueCandidates(ctx, site, budget)
		if err != nil {
			out.Failed++
			failures = append(failures, err)
			continue
		}
		budget -= len(cands)
		for _, c := range cands {
			switch ended, err := s.sweepOne(ctx, c); {
			case err != nil:
				out.Failed++
				failures = append(failures, fmt.Errorf("session %s: %w", c.ID(), err))
			case ended:
				out.Ended++
			}
		}
	}
	return out, errors.Join(failures...)
}

// dueCandidates reads, without a lock, the sessions of the site that reached the cap of its policy.
func (s *Service) dueCandidates(ctx context.Context, site shared.SiteCode, limit int) ([]*session.Session, error) {
	pol, err := s.policyOf(ctx, site)
	if err != nil {
		return nil, err
	}
	return s.d.Sessions.ListActive(ctx, repository.ActiveFilter{Site: site, StartedAtOrBefore: s.d.Clock.Now().Add(-pol.SessionMax()), Limit: limit})
}

// sweepOne ends one candidate in a unit of work of its own, if it is still due under the locks.
func (s *Service) sweepOne(ctx context.Context, c *session.Session) (bool, error) {
	var ended bool
	err := s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		pol, err := s.policyOf(ctx, c.Site())
		if err != nil {
			return err
		}
		_, ended, err = s.endUnderLock(ctx, now, c, session.ReasonSessionExpired, func(sess *session.Session) bool { return dueUnder(sess, pol, now) })
		return err
	})
	return ended, err
}

// dueUnder reports whether the session is still active and at its cap under the policy at now.
func dueUnder(sess *session.Session, pol *policy.Policy, now time.Time) bool {
	return sess.Due(now, pol.SessionMax())
}
