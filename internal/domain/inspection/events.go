package inspection

import (
	"fmt"
	"slices"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// UnitAfter is what the unit is once the inspection has been applied to it: the facts the event carries so a
// consumer reads nothing back. Status and Version are those AFTER the command, like every unit event; the unit
// rules (a PASS leaves the unit AVAILABLE, a FAIL leaves it OUT_OF_SERVICE) are the unit's own, and the event
// refuses a state that does not follow from the result.
type UnitAfter struct {
	Code     shared.UnitCode
	TypeCode shared.TypeCode
	Status   equipment.Status
	Version  shared.Version
}

// PreUseInspectionRecorded is raised when an inspection is recorded. It carries the unit's version and status after
// the command, so a consumer that keeps the highest version per unit needs nothing else; the event of the unit's own
// change of status, when there is one, carries the same version and status. FailedItemCodes is present only on a
// FAIL and ValidUntil only on a PASS (zero otherwise): both are omitted when absent.
type PreUseInspectionRecorded struct {
	InspectionID    shared.InspectionID
	UnitID          shared.UnitID
	Site            shared.SiteCode
	UnitCode        shared.UnitCode
	TypeCode        shared.TypeCode
	TemplateID      shared.TemplateID
	TemplateVersion int
	Associate       shared.AssociateID
	Result          Result
	FailedItemCodes []ItemCode
	RecordedAt      time.Time
	// ValidUntil is the end of the window of a PASS, computed with the policy at the time of recording; it is
	// informational, freshness is judged again at every sign-on.
	ValidUntil time.Time
	UnitStatus equipment.Status
	Version    shared.Version
}

// EventName returns "PreUseInspectionRecorded".
func (PreUseInspectionRecorded) EventName() string { return "PreUseInspectionRecorded" }

// Recorded returns the event of this inspection given the unit as it is after the result was applied and the site's
// validity window in hours. It is ErrInvalidUnitState when the unit facts are not a state this result leaves a unit
// in, and ErrInvalidValidity when the window is not 1..24 hours.
func (i *PreUseInspection) Recorded(after UnitAfter, validityHours int) (PreUseInspectionRecorded, error) {
	if !ValidValidityHours(validityHours) {
		return PreUseInspectionRecorded{}, fmt.Errorf("%w: %d", ErrInvalidValidity, validityHours)
	}
	if !after.Code.Valid() || !after.TypeCode.Valid() || after.Version < 1 || after.Status != i.statusAfter() {
		return PreUseInspectionRecorded{}, fmt.Errorf("%w: unit %q of type %q is %q at version %d after a %s", ErrInvalidUnitState,
			after.Code, after.TypeCode, after.Status, after.Version, i.result)
	}
	ev := PreUseInspectionRecorded{
		InspectionID: i.id, UnitID: i.unitID, Site: i.site, UnitCode: after.Code, TypeCode: after.TypeCode, TemplateID: i.templateID,
		TemplateVersion: i.templateVersion, Associate: i.associate, Result: i.result, RecordedAt: i.recordedAt,
		UnitStatus: after.Status, Version: after.Version,
	}
	if i.result == ResultFail {
		ev.FailedItemCodes = slices.Clone(i.failed)
		return ev, nil
	}
	ev.ValidUntil = i.recordedAt.Add(time.Duration(validityHours) * time.Hour)
	return ev, nil
}

// statusAfter is the status a unit is left in by this result.
func (i *PreUseInspection) statusAfter() equipment.Status {
	if i.result == ResultFail {
		return equipment.StatusOutOfService
	}
	return equipment.StatusAvailable
}
