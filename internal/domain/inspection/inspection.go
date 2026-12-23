package inspection

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Submission is everything a pre-use inspection is recorded from. The application mints the id and reads the time.
type Submission struct {
	ID        shared.InspectionID
	UnitID    shared.UnitID
	Site      shared.SiteCode
	Template  *Template
	Associate shared.AssociateID
	Answers   map[ItemCode]Answer
	At        time.Time
}

// PreUseInspection is the record of one checklist answered whole for one unit. It is immutable and append-only:
// there is no command on it, and it holds answer codes only. A failing inspection is a record like any other; its
// effect on the unit is the unit's own.
type PreUseInspection struct {
	id              shared.InspectionID
	unitID          shared.UnitID
	site            shared.SiteCode
	templateID      shared.TemplateID
	templateVersion int
	associate       shared.AssociateID
	answers         map[ItemCode]Answer
	result          Result
	failed          []ItemCode
	advisory        []ItemCode
	recordedAt      time.Time
}

// Submit evaluates the answers against the template and returns the record. A FAIL is a record, not an error;
// every error means nothing was recorded. The refusals of Evaluate come through unchanged; an invalid identity,
// site, associate or time is ErrInvalidInspection wrapping the cause.
func Submit(s Submission) (*PreUseInspection, error) {
	if err := checkSubmission(s); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInspection, err)
	}
	result, failed, advisory, err := Evaluate(s.Template, s.Answers)
	if err != nil {
		return nil, err
	}
	return &PreUseInspection{
		id: s.ID, unitID: s.UnitID, site: s.Site, templateID: s.Template.ID(), templateVersion: s.Template.Version(),
		associate: s.Associate, answers: maps.Clone(s.Answers), result: result, failed: failed, advisory: advisory,
		recordedAt: s.At.UTC(),
	}, nil
}

func checkSubmission(s Submission) error {
	switch {
	case !s.ID.Valid():
		return shared.ErrInvalidInspectionID
	case !s.UnitID.Valid():
		return shared.ErrInvalidUnitID
	case !s.Site.Valid():
		return shared.ErrInvalidSiteCode
	case !s.Associate.Valid():
		return shared.ErrInvalidAssociateID
	case s.At.IsZero():
		return fmt.Errorf("the recording time is required")
	}
	return nil
}

// ID returns the inspection id.
func (i *PreUseInspection) ID() shared.InspectionID { return i.id }

// UnitID returns the id of the unit that was inspected.
func (i *PreUseInspection) UnitID() shared.UnitID { return i.unitID }

// Site returns the site of the unit.
func (i *PreUseInspection) Site() shared.SiteCode { return i.site }

// TemplateID returns the id of the checklist that was answered.
func (i *PreUseInspection) TemplateID() shared.TemplateID { return i.templateID }

// TemplateVersion returns the version of the checklist that was answered.
func (i *PreUseInspection) TemplateVersion() int { return i.templateVersion }

// Associate returns who inspected, as an opaque id. It is evidence only: the pass belongs to the unit.
func (i *PreUseInspection) Associate() shared.AssociateID { return i.associate }

// Answers returns a copy of the answers, by item code.
func (i *PreUseInspection) Answers() map[ItemCode]Answer { return maps.Clone(i.answers) }

// Result returns PASS or FAIL.
func (i *PreUseInspection) Result() Result { return i.result }

// FailedItemCodes returns a copy of the required items answered DEFECT, sorted; nil when the result is PASS.
func (i *PreUseInspection) FailedItemCodes() []ItemCode { return slices.Clone(i.failed) }

// AdvisoryItemCodes returns a copy of the optional items answered DEFECT, sorted; nil when there are none.
func (i *PreUseInspection) AdvisoryItemCodes() []ItemCode { return slices.Clone(i.advisory) }

// RecordedAt returns the instant of the record, in UTC.
func (i *PreUseInspection) RecordedAt() time.Time { return i.recordedAt }
