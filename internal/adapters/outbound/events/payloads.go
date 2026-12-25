package events

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The payloads (`data`) are the stable facts of the event, in snake_case. Optional members are omitted when absent, so
// a member added later is no change for a reader that does not know it. Every instant is RFC 3339 in UTC. They carry
// no person: an associate and a station are opaque ids, and a reason is a code.

// instant writes an instant in UTC, with the digits it has and no more.
func instant(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// optionalInstant is instant for a moment that may be absent: the zero time is the empty string, which omitempty drops.
func optionalInstant(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return instant(t)
}

func capabilityNames(in []shared.Capability) []string {
	out := make([]string, len(in))
	for i, c := range in {
		out[i] = c.String()
	}
	return out
}

// typeLimitsData is the limits of a type that are set; the lift height is in metres, the type holds it in decimetres.
type typeLimitsData struct {
	MaxLoadKg      int     `json:"max_load_kg,omitempty"`
	MaxLiftHeightM float64 `json:"max_lift_height_m,omitempty"`
	Positions      int     `json:"positions,omitempty"`
}

// typeDefinedPayload is the payload of EquipmentTypeDefined: the full current definition of the type with its version.
type typeDefinedPayload struct {
	TypeCode                 string          `json:"type_code"`
	Name                     string          `json:"name"`
	Class                    string          `json:"class"`
	Capabilities             []string        `json:"capabilities"`
	RequiresPreUseCheck      bool            `json:"requires_pre_use_check"`
	LicenceQualification     string          `json:"licence_qualification,omitempty"`
	ChecklistTemplateID      string          `json:"checklist_template_id,omitempty"`
	ChecklistTemplateVersion int             `json:"checklist_template_version,omitempty"`
	Limits                   *typeLimitsData `json:"limits,omitempty"`
	Version                  int64           `json:"version"`
}

func typeDefinedData(v equipment.TypeDefined) typeDefinedPayload {
	d := typeDefinedPayload{
		TypeCode: v.Code.String(), Name: v.Name, Class: string(v.Class), Capabilities: capabilityNames(v.Capabilities),
		RequiresPreUseCheck: v.RequiresPreUseCheck, LicenceQualification: v.Licence.String(), Version: int64(v.Version),
	}
	if !v.Checklist.IsZero() {
		d.ChecklistTemplateID, d.ChecklistTemplateVersion = v.Checklist.TemplateID.String(), v.Checklist.Version
	}
	if !v.Limits.IsZero() {
		d.Limits = &typeLimitsData{MaxLoadKg: v.Limits.MaxLoadKg, MaxLiftHeightM: float64(v.Limits.MaxLiftHeightDm) / 10, Positions: v.Limits.Positions}
	}
	return d
}

// unitRegisteredPayload is the payload of EquipmentUnitRegistered.
type unitRegisteredPayload struct {
	UnitID   string `json:"unit_id"`
	Site     string `json:"site"`
	UnitCode string `json:"unit_code"`
	TypeCode string `json:"type_code"`
	Status   string `json:"status"`
	Version  int64  `json:"version"`
}

func unitRegisteredData(v equipment.UnitRegistered) unitRegisteredPayload {
	return unitRegisteredPayload{
		UnitID: v.UnitID.String(), Site: v.Site.String(), UnitCode: v.UnitCode.String(), TypeCode: v.TypeCode.String(),
		Status: string(v.Status), Version: int64(v.Version),
	}
}

// availabilityPayload is the payload of EquipmentAvailabilityChanged: the status after, the one before and, only for a
// unit that went out of service, the reason.
type availabilityPayload struct {
	UnitID         string `json:"unit_id"`
	Site           string `json:"site"`
	UnitCode       string `json:"unit_code"`
	TypeCode       string `json:"type_code"`
	Status         string `json:"status"`
	PreviousStatus string `json:"previous_status"`
	ReasonCode     string `json:"reason_code,omitempty"`
	Version        int64  `json:"version"`
}

func availabilityData(v equipment.AvailabilityChanged) availabilityPayload {
	d := availabilityPayload{
		UnitID: v.UnitID.String(), Site: v.Site.String(), UnitCode: v.UnitCode.String(), TypeCode: v.TypeCode.String(),
		Status: string(v.Status), PreviousStatus: string(v.PreviousStatus), Version: int64(v.Version),
	}
	if v.Status == equipment.StatusOutOfService {
		d.ReasonCode = string(v.Reason)
	}
	return d
}

// sessionLimitsData is the snapshot of the unit's limits a session carries: the ones that are set.
type sessionLimitsData struct {
	Positions int `json:"positions,omitempty"`
	MaxLoadKg int `json:"max_load_kg,omitempty"`
}

// signedOnPayload is the payload of EquipmentSignedOn.
type signedOnPayload struct {
	SessionID         string             `json:"session_id"`
	UnitID            string             `json:"unit_id"`
	Site              string             `json:"site"`
	UnitCode          string             `json:"unit_code"`
	TypeCode          string             `json:"type_code"`
	AssociateID       string             `json:"associate_id"`
	StationID         string             `json:"station_id,omitempty"`
	Capabilities      []string           `json:"capabilities"`
	Limits            *sessionLimitsData `json:"limits,omitempty"`
	StartedAt         string             `json:"started_at"`
	LicenceChecked    bool               `json:"licence_checked"`
	InspectionChecked bool               `json:"inspection_checked"`
	UnitStatus        string             `json:"unit_status"`
	Version           int64              `json:"version"`
}

func signedOnData(v session.SignedOn) signedOnPayload {
	d := signedOnPayload{
		SessionID: v.SessionID.String(), UnitID: v.UnitID.String(), Site: v.Site.String(), UnitCode: v.UnitCode.String(),
		TypeCode: v.TypeCode.String(), AssociateID: v.AssociateID.String(), StationID: v.StationID.String(),
		Capabilities: capabilityNames(v.Capabilities), StartedAt: instant(v.StartedAt), LicenceChecked: v.LicenceChecked,
		InspectionChecked: v.InspectionChecked, UnitStatus: string(v.UnitStatus), Version: int64(v.UnitVersion),
	}
	if v.Limits != (session.Limits{}) {
		d.Limits = &sessionLimitsData{Positions: v.Limits.Positions, MaxLoadKg: v.Limits.MaxLoadKg}
	}
	return d
}

// signedOffPayload is the payload of EquipmentSignedOff: every end of a session, whatever the reason.
type signedOffPayload struct {
	SessionID   string `json:"session_id"`
	UnitID      string `json:"unit_id"`
	Site        string `json:"site"`
	UnitCode    string `json:"unit_code"`
	TypeCode    string `json:"type_code"`
	AssociateID string `json:"associate_id"`
	StationID   string `json:"station_id,omitempty"`
	EndedAt     string `json:"ended_at"`
	ReasonCode  string `json:"reason_code"`
	UnitStatus  string `json:"unit_status"`
	Version     int64  `json:"version"`
}

func signedOffData(v session.SignedOff) signedOffPayload {
	return signedOffPayload{
		SessionID: v.SessionID.String(), UnitID: v.UnitID.String(), Site: v.Site.String(), UnitCode: v.UnitCode.String(),
		TypeCode: v.TypeCode.String(), AssociateID: v.AssociateID.String(), StationID: v.StationID.String(),
		EndedAt: instant(v.EndedAt), ReasonCode: string(v.Reason), UnitStatus: string(v.UnitStatus), Version: int64(v.UnitVersion),
	}
}

// inspectionPayload is the payload of PreUseInspectionRecorded. The failed item codes are there only on a FAIL and the
// end of the window only on a PASS.
type inspectionPayload struct {
	InspectionID    string   `json:"inspection_id"`
	UnitID          string   `json:"unit_id"`
	Site            string   `json:"site"`
	UnitCode        string   `json:"unit_code"`
	TypeCode        string   `json:"type_code"`
	TemplateID      string   `json:"template_id"`
	TemplateVersion int      `json:"template_version"`
	AssociateID     string   `json:"associate_id"`
	Result          string   `json:"result"`
	FailedItemCodes []string `json:"failed_item_codes,omitempty"`
	RecordedAt      string   `json:"recorded_at"`
	ValidUntil      string   `json:"valid_until,omitempty"`
	UnitStatus      string   `json:"unit_status"`
	Version         int64    `json:"version"`
}

func inspectionData(v inspection.PreUseInspectionRecorded) inspectionPayload {
	failed := make([]string, len(v.FailedItemCodes))
	for i, c := range v.FailedItemCodes {
		failed[i] = string(c)
	}
	return inspectionPayload{
		InspectionID: v.InspectionID.String(), UnitID: v.UnitID.String(), Site: v.Site.String(), UnitCode: v.UnitCode.String(),
		TypeCode: v.TypeCode.String(), TemplateID: v.TemplateID.String(), TemplateVersion: v.TemplateVersion,
		AssociateID: v.Associate.String(), Result: string(v.Result), FailedItemCodes: failed, RecordedAt: instant(v.RecordedAt),
		ValidUntil: optionalInstant(v.ValidUntil), UnitStatus: string(v.UnitStatus), Version: int64(v.Version),
	}
}
