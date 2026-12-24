package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// GetSitePolicy returns the policy of a site: the stored one, or the default (both switches off, 8 hours of
// inspection validity, a 12 hour session cap, version 0) for a site that never stored one.
func (s *Service) GetSitePolicy(ctx context.Context, site string) (views.PolicyView, error) {
	st, err := shared.NewSiteCode(site)
	if err != nil {
		return views.PolicyView{}, err
	}
	p, err := s.policyOf(ctx, st)
	if err != nil {
		return views.PolicyView{}, err
	}
	return toPolicyView(p), nil
}

// ChangeSitePolicy replaces the settings of a site, in one unit of work, and answers the policy as it is after. The
// caller names the version it read (0 for a site that stored none): any other stored version is
// repository.ErrConcurrentUpdate before anything else is looked at. Hours outside 1..24 are policy.ErrInvalidPolicy;
// turning the licence check on while the licence feed never delivered is policy.ErrLicenceFeedNotLive, which is
// retryable. Settings equal to the stored ones change nothing, store nothing and keep the version. Nothing is
// published: no consumer needs the policy.
func (s *Service) ChangeSitePolicy(ctx context.Context, in ChangePolicyInput) (views.PolicyView, error) {
	st, err := shared.NewSiteCode(in.Site)
	if err != nil {
		return views.PolicyView{}, err
	}
	var out views.PolicyView
	err = s.inUnit(ctx, func(ctx context.Context, _ time.Time) error {
		p, err := s.policyOf(ctx, st)
		if err != nil {
			return err
		}
		loaded := int64(p.Version())
		if in.ExpectedVersion != loaded {
			return fmt.Errorf("%w: the policy of %s is at version %d, not %d", repository.ErrConcurrentUpdate, st, loaded, in.ExpectedVersion)
		}
		_, live, err := s.d.Feed.LastAppliedAt(ctx)
		if err != nil {
			return err
		}
		changed, err := p.Change(policy.Settings{
			LicenceCheck: in.LicenceCheck, PreUseGate: in.PreUseGate, InspectionValidityHours: in.InspectionValidityHours, SessionMaxHours: in.SessionMaxHours,
		}, live)
		if err != nil {
			return err
		}
		out = toPolicyView(p)
		if !changed {
			return nil
		}
		return s.d.Policies.Save(ctx, p, loaded)
	})
	if err != nil {
		return views.PolicyView{}, err
	}
	return out, nil
}
