package http

import (
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
)

// registerUnitRequest is the body of POST /sites/{site}/equipment-units; the site is the path's.
type registerUnitRequest struct {
	UnitCode string `json:"unit_code"`
	TypeCode string `json:"type_code"`
}

// takeOutOfServiceRequest is the body of POST .../out-of-service-periods: a reason code, never free text.
type takeOutOfServiceRequest struct {
	Reason string `json:"reason"`
}

// outOfServiceBody is why and since when a unit is out of service.
type outOfServiceBody struct {
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// unitBody is an equipment unit. out_of_service is present exactly while the unit is out of service; last_pass_at when
// it holds a pre-use pass, and inspection_valid_until with it.
type unitBody struct {
	UnitID               string            `json:"unit_id"`
	Site                 string            `json:"site"`
	UnitCode             string            `json:"unit_code"`
	TypeCode             string            `json:"type_code"`
	Status               string            `json:"status"`
	OutOfService         *outOfServiceBody `json:"out_of_service,omitempty"`
	LastPassAt           *time.Time        `json:"last_pass_at,omitempty"`
	InspectionValidUntil *time.Time        `json:"inspection_valid_until,omitempty"`
	Version              int64             `json:"version"`
}

func toUnitBody(v views.UnitView) unitBody {
	b := unitBody{
		UnitID: v.ID, Site: v.Site, UnitCode: v.Code, TypeCode: v.TypeCode, Status: v.Status,
		LastPassAt: v.LastPassAt, InspectionValidUntil: v.InspectionValidUntil, Version: v.Version,
	}
	if v.OutOfService != nil {
		b.OutOfService = &outOfServiceBody{Reason: v.OutOfService.Reason, Since: v.OutOfService.Since}
	}
	return b
}

// unitListBody is a page of units.
type unitListBody struct {
	Items      []unitBody `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}
