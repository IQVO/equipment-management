package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// SubmitInspection records a pre-use inspection of a unit and applies its result to the unit, in ONE unit of work:
// it inserts the inspection, moves the unit (a PASS records the pass and leaves it available, a FAIL takes it out
// of service for FAILED_INSPECTION whatever the site's policy says) and appends PreUseInspectionRecorded and then the
// unit's own AvailabilityChanged, when the status changed. A FAIL is a successful record, not an error.
//
// It refuses, in this order: a malformed associate, site or unit code; a unit that does not exist; a type that
// requires no check (ErrInspectionNotRequired); a unit out of service, in use or charging (ErrUnitOutOfService,
// ErrUnitInUse, ErrUnitNotAvailable); a checklist version other than the one the type pins
// (ErrTemplateVersionStale); then the refusals of the evaluation. A unit in use is never inspected: its operator
// reports a defect instead.
func (s *Service) SubmitInspection(ctx context.Context, in SubmitInspectionInput) (out views.RecordedView, err error) {
	defer func() { s.countInspection(ctx, out.Inspection.Result, err) }()
	st, uc, err := unitKey(in.Site, in.UnitCode)
	if err != nil {
		return views.RecordedView{}, err
	}
	associate, err := shared.NewAssociateID(in.AssociateID)
	if err != nil {
		return views.RecordedView{}, err
	}
	err = s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		u, ty, err := s.loadInspectable(ctx, st, uc)
		if err != nil {
			return err
		}
		tpl, err := s.pinnedTemplate(ctx, ty, in.TemplateVersion)
		if err != nil {
			return err
		}
		pol, err := s.policyOf(ctx, st)
		if err != nil {
			return err
		}
		rec, err := inspection.Submit(inspection.Submission{
			ID: s.d.Ids.NewInspectionID(), UnitID: u.ID(), Site: st, Template: tpl, Associate: associate, Answers: in.answers(), At: now,
		})
		if err != nil {
			return err
		}
		out, err = s.apply(ctx, now, u, rec, pol.InspectionValidityHours())
		return err
	})
	if err != nil {
		return views.RecordedView{}, err
	}
	return out, nil
}

func (s *Service) countInspection(ctx context.Context, result string, err error) {
	if s.d.Metrics == nil {
		return
	}
	outcome, reason := outcomePass, ""
	switch {
	case err != nil:
		outcome, reason = refusal(err)
	case result == string(inspection.ResultFail):
		outcome = outcomeFail
	}
	s.d.Metrics.Inspection(ctx, outcome, reason)
}

// loadInspectable loads the unit under lock and its type, and checks the preconditions that need them.
func (s *Service) loadInspectable(ctx context.Context, st shared.SiteCode, uc shared.UnitCode) (*equipment.Unit, *equipment.Type, error) {
	u, err := s.d.Units.GetByKeyForUpdate(ctx, st, uc)
	if err != nil {
		return nil, nil, notFound(err, unitWhat(st, uc))
	}
	ty, err := s.d.Types.Get(ctx, u.TypeCode())
	if err != nil {
		return nil, nil, fmt.Errorf("%w: the type of unit %s: %w", ErrInconsistentData, uc, err)
	}
	if err := inspectable(ty, u); err != nil {
		return nil, nil, err
	}
	return u, ty, nil
}

// pinnedTemplate returns the checklist version the type pins, refusing an inspection that answered another one.
func (s *Service) pinnedTemplate(ctx context.Context, ty *equipment.Type, answered int) (*inspection.Template, error) {
	pinned := ty.Checklist()
	if answered != pinned.Version {
		return nil, fmt.Errorf("%w: %s version %d was answered, the type pins %d", ErrTemplateVersionStale, pinned.TemplateID, answered, pinned.Version)
	}
	tpl, err := s.d.Templates.Get(ctx, pinned.TemplateID, pinned.Version)
	if err != nil {
		return nil, fmt.Errorf("%w: the checklist of type %s: %w", ErrInconsistentData, ty.Code(), err)
	}
	return tpl, nil
}

// apply stores the inspection, applies its result to the unit and appends the events, inside the caller's unit of
// work: PreUseInspectionRecorded first, then the unit's own change of status when there was one.
func (s *Service) apply(ctx context.Context, now time.Time, u *equipment.Unit, rec *inspection.PreUseInspection, validityHours int) (views.RecordedView, error) {
	loaded := int64(u.Version())
	if err := applyResult(u, rec, now); err != nil {
		return views.RecordedView{}, err
	}
	ev, err := rec.Recorded(inspection.UnitAfter{Code: u.Code(), TypeCode: u.TypeCode(), Status: u.Status(), Version: u.Version()}, validityHours)
	if err != nil {
		return views.RecordedView{}, err
	}
	if err := s.d.Inspections.Add(ctx, rec); err != nil {
		return views.RecordedView{}, err
	}
	out := views.RecordedView{
		Inspection: toInspectionView(rec), UnitCode: u.Code().String(), UnitStatus: string(u.Status()), UnitVersion: int64(u.Version()),
		ValidUntil: instantPtr(ev.ValidUntil),
	}
	if err := s.d.Units.Save(ctx, u, loaded); err != nil {
		return views.RecordedView{}, err
	}
	return out, s.d.Events.Append(ctx, append([]ports.Event{ev}, eventsOf(u.PullEvents())...)...)
}

// inspectable is the preconditions that need the unit and its type.
func inspectable(ty *equipment.Type, u *equipment.Unit) error {
	if !ty.RequiresPreUseCheck() {
		return fmt.Errorf("%w: type %s", ErrInspectionNotRequired, ty.Code())
	}
	switch u.Status() {
	case equipment.StatusOutOfService:
		return fmt.Errorf("%w: unit %s", ErrUnitOutOfService, u.Code())
	case equipment.StatusInUse:
		return fmt.Errorf("%w: unit %s", ErrUnitInUse, u.Code())
	case equipment.StatusCharging:
		return fmt.Errorf("%w: unit %s is charging", ErrUnitNotAvailable, u.Code())
	}
	return nil
}

// applyResult moves the unit as the inspection says: a PASS records the pass, a FAIL takes the unit out of service.
func applyResult(u *equipment.Unit, rec *inspection.PreUseInspection, now time.Time) error {
	if rec.Result() == inspection.ResultFail {
		return u.RecordFail(now)
	}
	return u.RecordPass(now)
}

// GetInspection returns the inspection with the id.
func (s *Service) GetInspection(ctx context.Context, id string) (views.InspectionView, error) {
	iid, err := shared.NewInspectionID(id)
	if err != nil {
		return views.InspectionView{}, err
	}
	rec, err := s.d.Inspections.Get(ctx, iid)
	if err != nil {
		return views.InspectionView{}, notFound(err, "inspection "+iid.String())
	}
	return toInspectionView(rec), nil
}

// ListInspections returns a page of the inspections of one unit, newest first. A unit that does not exist is a
// not-found; one with no inspection is an empty page.
func (s *Service) ListInspections(ctx context.Context, q ListInspectionsQuery) (views.Page[views.InspectionView], error) {
	none := views.Page[views.InspectionView]{}
	st, uc, err := unitKey(q.Site, q.UnitCode)
	if err != nil {
		return none, err
	}
	limit, fetch, err := pageSize(q.Limit)
	if err != nil {
		return none, err
	}
	after, err := inspectionCursor(q.Cursor)
	if err != nil {
		return none, err
	}
	u, err := s.d.Units.GetByKey(ctx, st, uc)
	if err != nil {
		return none, notFound(err, unitWhat(st, uc))
	}
	rows, err := s.d.Inspections.ListByUnit(ctx, repository.InspectionFilter{UnitID: u.ID(), Limit: fetch, After: after})
	if err != nil {
		return none, err
	}
	page, more := paging.Trim(rows, limit)
	out := views.Page[views.InspectionView]{Items: make([]views.InspectionView, 0, len(page))}
	for _, rec := range page {
		out.Items = append(out.Items, toInspectionView(rec))
	}
	if more {
		out.NextCursor = inspectionToken(page[len(page)-1])
	}
	return out, nil
}
