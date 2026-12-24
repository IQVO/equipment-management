package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/policy"
)

// changeUnit runs one command on the unit of the site inside one unit of work: it loads the unit under lock, lets
// apply call the aggregate, saves it with the version it loaded and appends its events. The site's policy is read
// once and handed to apply.
func (s *Service) changeUnit(ctx context.Context, site, code string, apply func(ctx context.Context, now time.Time, u *equipment.Unit, pol *policy.Policy) error) (views.UnitView, error) {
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
		pol, err := s.policyOf(ctx, st)
		if err != nil {
			return err
		}
		loaded := int64(u.Version())
		if err := apply(ctx, now, u, pol); err != nil {
			return err
		}
		out = toUnitView(u, pol.InspectionValidityHours())
		return s.saveUnit(ctx, u, loaded)
	})
	if err != nil {
		return views.UnitView{}, err
	}
	return out, nil
}

// TakeUnitOutOfService takes a unit out of service for a reason a person may name (REPAIR, DAMAGE, MAINTENANCE or
// OTHER; equipment.ErrInvalidReason otherwise). A unit already out of service is equipment.ErrAlreadyOutOfService.
//
// A unit in use is refused with ErrUnitInUse and left as it is: it has a session, and only the session may end its
// use, in the same unit of work, before the unit leaves service. The sessions come in a later change, which replaces
// this refusal by ending the session first. It raises AvailabilityChanged.
func (s *Service) TakeUnitOutOfService(ctx context.Context, site, code, reason string) (views.UnitView, error) {
	r := equipment.OutOfServiceReason(reason)
	if !r.Commandable() {
		return views.UnitView{}, equipment.ErrInvalidReason
	}
	return s.changeUnit(ctx, site, code, func(_ context.Context, now time.Time, u *equipment.Unit, _ *policy.Policy) error {
		if u.Status() == equipment.StatusInUse {
			return fmt.Errorf("%w: unit %s", ErrUnitInUse, u.Code())
		}
		return u.TakeOutOfService(now, r)
	})
}

// ReturnUnitToService brings a unit that is out of service back: to awaiting inspection when its type requires a
// check and the site's pre-use gate is on, to available otherwise. A unit that is not out of service is
// equipment.ErrNotOutOfService. It raises AvailabilityChanged.
func (s *Service) ReturnUnitToService(ctx context.Context, site, code string) (views.UnitView, error) {
	return s.changeUnit(ctx, site, code, func(ctx context.Context, now time.Time, u *equipment.Unit, pol *policy.Policy) error {
		ty, err := s.d.Types.Get(ctx, u.TypeCode())
		if err != nil {
			return fmt.Errorf("%w: the type of unit %s: %w", ErrInconsistentData, u.Code(), err)
		}
		return u.ReturnToService(now, ty, pol.PreUseGate())
	})
}

// StartCharging puts an available unit on its charger; a charging unit refuses sign-on. Any other status is
// equipment.ErrIllegalTransition. It raises AvailabilityChanged.
func (s *Service) StartCharging(ctx context.Context, site, code string) (views.UnitView, error) {
	return s.changeUnit(ctx, site, code, func(_ context.Context, now time.Time, u *equipment.Unit, _ *policy.Policy) error {
		return u.StartCharging(now)
	})
}

// EndCharging takes a charging unit off its charger and makes it available. Any other status is
// equipment.ErrIllegalTransition. It raises AvailabilityChanged.
func (s *Service) EndCharging(ctx context.Context, site, code string) (views.UnitView, error) {
	return s.changeUnit(ctx, site, code, func(_ context.Context, now time.Time, u *equipment.Unit, _ *policy.Policy) error {
		return u.EndCharging(now)
	})
}
