package http

import (
	"time"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// submitInspectionRequest is the body of POST .../inspections: who inspected (an opaque id), the checklist version
// answered and one answer code per item. There is no member for a note or a photo: an inspection is codes only.
type submitInspectionRequest struct {
	AssociateID     string            `json:"associate_id"`
	TemplateVersion *whole            `json:"template_version"`
	Answers         map[string]string `json:"answers"`
}

func (r submitInspectionRequest) input(site, unit string) (usecases.SubmitInspectionInput, error) {
	if r.TemplateVersion == nil {
		return usecases.SubmitInspectionInput{}, malformed("template_version is required: the version of the checklist you answered")
	}
	return usecases.SubmitInspectionInput{
		Site: site, UnitCode: unit, AssociateID: r.AssociateID, TemplateVersion: int(*r.TemplateVersion), Answers: r.Answers,
	}, nil
}

// inspectionBody is a stored pre-use inspection. The code lists are arrays, empty when there is nothing to list.
type inspectionBody struct {
	InspectionID      string            `json:"inspection_id"`
	UnitID            string            `json:"unit_id"`
	Site              string            `json:"site"`
	TemplateID        string            `json:"template_id"`
	TemplateVersion   int               `json:"template_version"`
	AssociateID       string            `json:"associate_id"`
	Answers           map[string]string `json:"answers"`
	Result            string            `json:"result"`
	FailedItemCodes   []string          `json:"failed_item_codes"`
	AdvisoryItemCodes []string          `json:"advisory_item_codes"`
	RecordedAt        time.Time         `json:"recorded_at"`
}

func toInspectionBody(v views.InspectionView) inspectionBody {
	return inspectionBody{
		InspectionID: v.ID, UnitID: v.UnitID, Site: v.Site, TemplateID: v.TemplateID, TemplateVersion: v.TemplateVersion, AssociateID: v.AssociateID,
		Answers: v.Answers, Result: v.Result, FailedItemCodes: nonNil(v.FailedItemCodes), AdvisoryItemCodes: nonNil(v.AdvisoryItemCodes), RecordedAt: v.RecordedAt,
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// recordedBody is an inspection as it was just recorded: the record and what it did to the unit. valid_until is the
// end of the pass and is present only for a PASS.
type recordedBody struct {
	inspectionBody
	UnitCode    string     `json:"unit_code"`
	UnitStatus  string     `json:"unit_status"`
	UnitVersion int64      `json:"unit_version"`
	ValidUntil  *time.Time `json:"valid_until,omitempty"`
}

// inspectionListBody is a page of inspections, newest first.
type inspectionListBody struct {
	Items      []inspectionBody `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}
