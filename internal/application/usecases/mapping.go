package usecases

import (
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

func toTypeView(t *equipment.Type) views.TypeView {
	d := t.Definition()
	caps := make([]string, len(d.Capabilities))
	for i, c := range d.Capabilities {
		caps[i] = c.String()
	}
	return views.TypeView{
		Code: d.Code.String(), Name: d.Name, Class: string(d.Class), Capabilities: caps,
		Limits:               views.LimitsView{MaxLoadKg: d.Limits.MaxLoadKg, MaxLiftHeightDm: d.Limits.MaxLiftHeightDm, Positions: d.Limits.Positions},
		LicenceQualification: d.Licence.String(), RequiresPreUseCheck: d.RequiresPreUseCheck, ChecklistTemplateID: d.Checklist.TemplateID.String(),
		ChecklistTemplateVersion: d.Checklist.Version, Version: int64(t.Version()),
	}
}

// toUnitView builds the view of a unit; validityHours is the window of the unit's site, which turns the last pass
// into the instant it stops covering a sign-on.
func toUnitView(u *equipment.Unit, validityHours int) views.UnitView {
	v := views.UnitView{
		ID: u.ID().String(), Site: u.Site().String(), Code: u.Code().String(), TypeCode: u.TypeCode().String(), Status: string(u.Status()),
		Version: int64(u.Version()),
	}
	if oos, ok := u.OutOfService(); ok {
		v.OutOfService = &views.OutOfServiceView{Reason: string(oos.Reason), Since: oos.Since}
	}
	if pass, ok := u.LastPassAt(); ok {
		v.LastPassAt = &pass
		if until, ok := inspection.ValidUntil(&pass, validityHours); ok {
			v.InspectionValidUntil = &until
		}
	}
	return v
}

func toTemplateView(t *inspection.Template) views.TemplateView {
	items := make([]views.ItemView, 0, len(t.Items()))
	for _, it := range t.Items() {
		items = append(items, views.ItemView{Code: it.Code.String(), Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable})
	}
	return views.TemplateView{ID: t.ID().String(), Version: t.Version(), Title: t.Title(), Items: items, PublishedAt: t.PublishedAt()}
}

func toInspectionView(i *inspection.PreUseInspection) views.InspectionView {
	answers := make(map[string]string, len(i.Answers()))
	for code, a := range i.Answers() {
		answers[code.String()] = string(a)
	}
	return views.InspectionView{
		ID: i.ID().String(), UnitID: i.UnitID().String(), Site: i.Site().String(), TemplateID: i.TemplateID().String(), TemplateVersion: i.TemplateVersion(),
		AssociateID: i.Associate().String(), Answers: answers, Result: string(i.Result()), FailedItemCodes: codeStrings(i.FailedItemCodes()),
		AdvisoryItemCodes: codeStrings(i.AdvisoryItemCodes()), RecordedAt: i.RecordedAt(),
	}
}

func codeStrings(codes []inspection.ItemCode) []string {
	if len(codes) == 0 {
		return nil
	}
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = c.String()
	}
	return out
}

// instantPtr returns the address of a non-zero instant, nil for the zero one.
func instantPtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func toSessionView(s *session.Session) views.SessionView {
	caps := make([]string, 0, len(s.Capabilities()))
	for _, c := range s.Capabilities() {
		caps = append(caps, c.String())
	}
	station, _ := s.Station()
	v := views.SessionView{
		ID: s.ID().String(), UnitID: s.UnitID().String(), Site: s.Site().String(), UnitCode: s.UnitCode().String(), TypeCode: s.TypeCode().String(),
		AssociateID: s.Associate().String(), StationID: station.String(), Capabilities: caps,
		Limits: views.LimitsView{MaxLoadKg: s.Limits().MaxLoadKg, Positions: s.Limits().Positions}, Status: string(s.Status()), StartedAt: s.StartedAt(),
		Version: int64(s.Version()),
	}
	if at, ended := s.EndedAt(); ended {
		v.EndedAt = &at
	}
	if reason, ended := s.EndedReason(); ended {
		v.EndedReason = string(reason)
	}
	return v
}

func toPolicyView(p *policy.Policy) views.PolicyView {
	set := p.Settings()
	return views.PolicyView{
		Site: p.Site().String(), LicenceCheck: set.LicenceCheck, PreUseGate: set.PreUseGate, InspectionValidityHours: set.InspectionValidityHours,
		SessionMaxHours: set.SessionMaxHours, Version: int64(p.Version()),
	}
}
