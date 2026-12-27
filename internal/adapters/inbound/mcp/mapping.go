package mcp

import (
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

// The tool outputs: the REST bodies' field names (snake_case), ids and codes only. An associate and a station are opaque
// ids; no name, contact data or free text of an operator is part of any output.

type outOfServiceOut struct {
	Reason string    `json:"reason" jsonschema:"why the unit is out of service: FAILED_INSPECTION, DEFECT_REPORTED, REPAIR, DAMAGE, MAINTENANCE or OTHER"`
	Since  time.Time `json:"since" jsonschema:"since when"`
}

type unitOut struct {
	UnitID               string           `json:"unit_id"`
	Site                 string           `json:"site"`
	UnitCode             string           `json:"unit_code"`
	TypeCode             string           `json:"type_code"`
	Status               string           `json:"status" jsonschema:"AVAILABLE, IN_USE, AWAITING_INSPECTION, OUT_OF_SERVICE or CHARGING"`
	OutOfService         *outOfServiceOut `json:"out_of_service,omitempty" jsonschema:"present exactly while the unit is OUT_OF_SERVICE"`
	LastPassAt           *time.Time       `json:"last_pass_at,omitempty" jsonschema:"when the unit last passed a pre-use inspection; absent without a pass"`
	InspectionValidUntil *time.Time       `json:"inspection_valid_until,omitempty" jsonschema:"until when that pass covers a sign-on (the pass plus the site's inspection validity); absent without a pass"`
	Version              int64            `json:"version"`
}

type unitPage struct {
	Items      []unitOut `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty" jsonschema:"pass as cursor to read the next page; absent on the last page"`
}

// limitsOut are the limits a session snapshots at sign-on: the load and the positions (a session holds no lift height).
type limitsOut struct {
	MaxLoadKg int `json:"max_load_kg,omitempty"`
	Positions int `json:"positions,omitempty"`
}

type sessionOut struct {
	SessionID    string     `json:"session_id"`
	UnitID       string     `json:"unit_id"`
	Site         string     `json:"site"`
	UnitCode     string     `json:"unit_code"`
	TypeCode     string     `json:"type_code"`
	AssociateID  string     `json:"associate_id" jsonschema:"the opaque id of the associate; never a name"`
	StationID    string     `json:"station_id,omitempty" jsonschema:"the opaque id of the station the sign-on named, when it named one"`
	Capabilities []string   `json:"capabilities" jsonschema:"the grants the session holds, sorted"`
	Limits       *limitsOut `json:"limits,omitempty" jsonschema:"the type's limits at sign-on; absent when it set none"`
	Status       string     `json:"status" jsonschema:"ACTIVE or ENDED"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	EndedReason  string     `json:"ended_reason,omitempty" jsonschema:"OPERATOR, SUPERVISOR, SESSION_EXPIRED, LICENCE_REVOKED, LICENCE_EXPIRED or UNIT_OUT_OF_SERVICE"`
	Version      int64      `json:"version"`
}

type sessionPage struct {
	Items      []sessionOut `json:"items"`
	NextCursor string       `json:"next_cursor,omitempty" jsonschema:"pass as cursor to read the next page; absent on the last page"`
}

type policyOut struct {
	Site                    string `json:"site"`
	LicenceCheck            bool   `json:"licence_check"`
	PreUseGate              bool   `json:"pre_use_gate"`
	InspectionValidityHours int    `json:"inspection_validity_hours"`
	SessionMaxHours         int    `json:"session_max_hours"`
	Version                 int64  `json:"version" jsonschema:"0 is the default of a site that stored no policy"`
}

type itemOut struct {
	ItemCode           string `json:"item_code"`
	Text               string `json:"text" jsonschema:"the wording the checklist's author wrote"`
	Required           bool   `json:"required"`
	AllowNotApplicable bool   `json:"allow_not_applicable"`
}

type templateOut struct {
	TemplateID  string    `json:"template_id"`
	Version     int       `json:"version"`
	Title       string    `json:"title"`
	Items       []itemOut `json:"items" jsonschema:"in the author's order"`
	PublishedAt time.Time `json:"published_at"`
}

func unitBody(v views.UnitView) unitOut {
	out := unitOut{UnitID: v.ID, Site: v.Site, UnitCode: v.Code, TypeCode: v.TypeCode, Status: v.Status,
		LastPassAt: v.LastPassAt, InspectionValidUntil: v.InspectionValidUntil, Version: v.Version}
	if v.OutOfService != nil {
		out.OutOfService = &outOfServiceOut{Reason: v.OutOfService.Reason, Since: v.OutOfService.Since}
	}
	return out
}

func sessionBody(v views.SessionView) sessionOut {
	caps := v.Capabilities
	if caps == nil {
		caps = []string{}
	}
	out := sessionOut{SessionID: v.ID, UnitID: v.UnitID, Site: v.Site, UnitCode: v.UnitCode, TypeCode: v.TypeCode, AssociateID: v.AssociateID,
		StationID: v.StationID, Capabilities: caps, Status: v.Status, StartedAt: v.StartedAt, EndedAt: v.EndedAt, EndedReason: v.EndedReason, Version: v.Version}
	if l := v.Limits; l.MaxLoadKg != 0 || l.Positions != 0 {
		out.Limits = &limitsOut{MaxLoadKg: l.MaxLoadKg, Positions: l.Positions}
	}
	return out
}

func policyBody(v views.PolicyView) policyOut {
	return policyOut{Site: v.Site, LicenceCheck: v.LicenceCheck, PreUseGate: v.PreUseGate, InspectionValidityHours: v.InspectionValidityHours,
		SessionMaxHours: v.SessionMaxHours, Version: v.Version}
}

func templateBody(v views.TemplateView) templateOut {
	items := make([]itemOut, len(v.Items))
	for i, it := range v.Items {
		items[i] = itemOut{ItemCode: it.Code, Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	return templateOut{TemplateID: v.ID, Version: v.Version, Title: v.Title, Items: items, PublishedAt: v.PublishedAt}
}

// unitStatuses are the statuses of a unit, as the domain declares them: the closed enum of the list filter.
func unitStatuses() []string {
	all := []equipment.Status{equipment.StatusAvailable, equipment.StatusInUse, equipment.StatusAwaitingInspection, equipment.StatusOutOfService, equipment.StatusCharging}
	out := make([]string, len(all))
	for i, s := range all {
		out[i] = string(s)
	}
	return out
}
