package mcp

import (
	"context"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func (d Deps) listEquipmentUnits(ctx context.Context, in listUnitsInput) (unitPage, error) {
	page, err := d.Reads.ListUnits(ctx, usecases.ListUnitsQuery{Site: in.Site, TypeCode: in.TypeCode, Status: in.Status, Limit: in.Limit, Cursor: in.Cursor})
	if err != nil {
		return unitPage{}, mapError(ctx, err)
	}
	out := unitPage{Items: make([]unitOut, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, u := range page.Items {
		out.Items = append(out.Items, unitBody(u))
	}
	return out, nil
}

func (d Deps) getEquipmentUnit(ctx context.Context, in unitInput) (unitOut, error) {
	v, err := d.Reads.GetUnit(ctx, in.Site, in.UnitCode)
	if err != nil {
		return unitOut{}, mapError(ctx, err)
	}
	return unitBody(v), nil
}

// listActiveSessions asks for ACTIVE sessions only: the status is not an argument of this tool.
func (d Deps) listActiveSessions(ctx context.Context, in listSessionsInput) (sessionPage, error) {
	page, err := d.Reads.ListSessions(ctx, usecases.ListSessionsQuery{Site: in.Site, Status: "ACTIVE", Limit: in.Limit, Cursor: in.Cursor})
	if err != nil {
		return sessionPage{}, mapError(ctx, err)
	}
	out := sessionPage{Items: make([]sessionOut, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, s := range page.Items {
		out.Items = append(out.Items, sessionBody(s))
	}
	return out, nil
}

func (d Deps) getEquipmentSession(ctx context.Context, in sessionInput) (sessionOut, error) {
	v, err := d.Reads.GetSession(ctx, in.SessionID)
	if err != nil {
		return sessionOut{}, mapError(ctx, err)
	}
	return sessionBody(v), nil
}

func (d Deps) getSitePolicy(ctx context.Context, in siteInput) (policyOut, error) {
	v, err := d.Reads.GetSitePolicy(ctx, in.Site)
	if err != nil {
		return policyOut{}, mapError(ctx, err)
	}
	return policyBody(v), nil
}

// getChecklistTemplate refuses a version below 1 itself: the use case would answer a not-found for a version that can
// never exist, which hides the mistake.
func (d Deps) getChecklistTemplate(ctx context.Context, in templateInput) (templateOut, error) {
	if in.Version < 1 {
		return templateOut{}, toolError("invalid-query", "version must be 1 or more")
	}
	v, err := d.Reads.GetTemplate(ctx, in.TemplateID, in.Version)
	if err != nil {
		return templateOut{}, mapError(ctx, err)
	}
	return templateBody(v), nil
}
