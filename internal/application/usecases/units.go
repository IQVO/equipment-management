package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// unitKey parses the natural key of a unit.
func unitKey(site, code string) (shared.SiteCode, shared.UnitCode, error) {
	st, err := shared.NewSiteCode(site)
	if err != nil {
		return "", "", err
	}
	uc, err := shared.NewUnitCode(code)
	if err != nil {
		return "", "", err
	}
	return st, uc, nil
}

func unitWhat(site shared.SiteCode, code shared.UnitCode) string {
	return "unit " + code.String() + " at " + site.String()
}

// RegisterUnit registers a unit of a type at a site. The unit starts awaiting inspection when its type requires a
// check and the site's pre-use gate is on, available otherwise. A type that is not defined is ErrTypeNotFound; a
// natural key that is taken is repository.ErrUnitAlreadyRegistered (held for ever). It raises UnitRegistered.
func (s *Service) RegisterUnit(ctx context.Context, site, code, typeCode string) (views.UnitView, error) {
	st, uc, err := unitKey(site, code)
	if err != nil {
		return views.UnitView{}, err
	}
	tc, err := shared.NewTypeCode(typeCode)
	if err != nil {
		return views.UnitView{}, err
	}
	var out views.UnitView
	err = s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		ty, err := s.d.Types.GetForShare(ctx, tc)
		if errors.Is(err, ports.ErrNotFound) {
			return fmt.Errorf("%w: %s", ErrTypeNotFound, tc)
		} else if err != nil {
			return err
		}
		pol, err := s.policyOf(ctx, st)
		if err != nil {
			return err
		}
		if _, err := s.d.Units.GetByKey(ctx, st, uc); err == nil {
			return fmt.Errorf("%w: %s", repository.ErrUnitAlreadyRegistered, unitWhat(st, uc))
		} else if !errors.Is(err, ports.ErrNotFound) {
			return err
		}
		u, err := equipment.RegisterUnit(now, s.d.Ids.NewUnitID(), st, uc, ty, pol.PreUseGate())
		if err != nil {
			return err
		}
		out = toUnitView(u, pol.InspectionValidityHours())
		return s.saveUnit(ctx, u, 0)
	})
	if err != nil {
		return views.UnitView{}, err
	}
	return out, nil
}

// saveUnit saves the unit guarded by the version loaded (0 for a new unit) and appends the events it raised, both
// inside the caller's unit of work.
func (s *Service) saveUnit(ctx context.Context, u *equipment.Unit, loaded int64) error {
	if err := s.d.Units.Save(ctx, u, loaded); err != nil {
		return err
	}
	return s.d.Events.Append(ctx, eventsOf(u.PullEvents())...)
}

// GetUnit returns the unit of the site with the code, with the instant its pass stops covering a sign-on.
func (s *Service) GetUnit(ctx context.Context, site, code string) (views.UnitView, error) {
	st, uc, err := unitKey(site, code)
	if err != nil {
		return views.UnitView{}, err
	}
	u, err := s.d.Units.GetByKey(ctx, st, uc)
	if err != nil {
		return views.UnitView{}, notFound(err, unitWhat(st, uc))
	}
	pol, err := s.policyOf(ctx, st)
	if err != nil {
		return views.UnitView{}, err
	}
	return toUnitView(u, pol.InspectionValidityHours()), nil
}

// ListUnits returns a page of the units of a site ordered by unit code, optionally of one type or one status.
func (s *Service) ListUnits(ctx context.Context, q ListUnitsQuery) (views.Page[views.UnitView], error) {
	none := views.Page[views.UnitView]{}
	st, err := shared.NewSiteCode(q.Site)
	if err != nil {
		return none, err
	}
	var tc shared.TypeCode
	if q.TypeCode != "" {
		if tc, err = shared.NewTypeCode(q.TypeCode); err != nil {
			return none, err
		}
	}
	status, err := statusFilter(q.Status)
	if err != nil {
		return none, err
	}
	limit, fetch, err := pageSize(q.Limit)
	if err != nil {
		return none, err
	}
	after, err := unitCursor(q.Cursor)
	if err != nil {
		return none, err
	}
	rows, err := s.d.Units.List(ctx, repository.UnitFilter{Site: st, TypeCode: tc, Status: status, Limit: fetch, After: after})
	if err != nil {
		return none, err
	}
	pol, err := s.policyOf(ctx, st)
	if err != nil {
		return none, err
	}
	page, more := paging.Trim(rows, limit)
	out := views.Page[views.UnitView]{Items: make([]views.UnitView, 0, len(page))}
	for _, u := range page {
		out.Items = append(out.Items, toUnitView(u, pol.InspectionValidityHours()))
	}
	if more {
		out.NextCursor = paging.Encode(page[len(page)-1].Code().String())
	}
	return out, nil
}
