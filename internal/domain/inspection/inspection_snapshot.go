package inspection

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// InspectionSnapshot is the persisted form of a PreUseInspection. It holds codes and identifiers only: there is no
// note, text or photo field, and a test pins that.
type InspectionSnapshot struct {
	ID                string
	UnitID            string
	Site              string
	TemplateID        string
	TemplateVersion   int
	Associate         string
	Answers           map[string]string
	Result            string
	FailedItemCodes   []string
	AdvisoryItemCodes []string
	RecordedAt        time.Time
}

// Snapshot returns the persisted form of the inspection.
func (i *PreUseInspection) Snapshot() InspectionSnapshot {
	s := InspectionSnapshot{
		ID: i.id.String(), UnitID: i.unitID.String(), Site: i.site.String(), TemplateID: i.templateID.String(),
		TemplateVersion: i.templateVersion, Associate: i.associate.String(), Answers: make(map[string]string, len(i.answers)),
		Result: string(i.result), FailedItemCodes: codeStrings(i.failed), AdvisoryItemCodes: codeStrings(i.advisory),
		RecordedAt: i.recordedAt,
	}
	for code, a := range i.answers {
		s.Answers[code.String()] = string(a)
	}
	return s
}

func codeStrings(codes []ItemCode) []string {
	if len(codes) == 0 {
		return nil
	}
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = c.String()
	}
	return out
}

// RestoreInspection rebuilds an inspection from its snapshot and re-checks every invariant that does not need the
// template: the identities, the answers, and that the result and the two lists of items agree with the answers.
// Any broken invariant is ErrInvalidSnapshot wrapping the cause.
func RestoreInspection(s InspectionSnapshot) (*PreUseInspection, error) {
	i := &PreUseInspection{
		id: shared.InspectionID(s.ID), unitID: shared.UnitID(s.UnitID), site: shared.SiteCode(s.Site),
		templateID: shared.TemplateID(s.TemplateID), templateVersion: s.TemplateVersion, associate: shared.AssociateID(s.Associate),
		answers: make(map[ItemCode]Answer, len(s.Answers)), result: Result(s.Result), recordedAt: s.RecordedAt.UTC(),
	}
	for code, a := range s.Answers {
		i.answers[ItemCode(code)] = Answer(a)
	}
	for _, c := range s.FailedItemCodes {
		i.failed = append(i.failed, ItemCode(c))
	}
	for _, c := range s.AdvisoryItemCodes {
		i.advisory = append(i.advisory, ItemCode(c))
	}
	if err := i.validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSnapshot, err)
	}
	return i, nil
}

func (i *PreUseInspection) validate() error {
	if err := checkSubmission(Submission{ID: i.id, UnitID: i.unitID, Site: i.site, Associate: i.associate, At: i.recordedAt}); err != nil {
		return err
	}
	if !i.templateID.Valid() || i.templateVersion < 1 || !i.result.Valid() || len(i.answers) == 0 {
		return fmt.Errorf("template %q version %d, result %q and %d answers", i.templateID, i.templateVersion, i.result, len(i.answers))
	}
	for code, a := range i.answers {
		if !code.Valid() || !a.Valid() {
			return fmt.Errorf("answer %q to item %q", a, code)
		}
	}
	return i.validateDefects()
}

// validateDefects checks that the failed and the advisory items are sorted, are items answered DEFECT, share none,
// leave no DEFECT out, and that the result is FAIL exactly when something failed.
func (i *PreUseInspection) validateDefects() error {
	for _, list := range [][]ItemCode{i.failed, i.advisory} {
		if !slices.IsSorted(list) || len(slices.Compact(slices.Clone(list))) != len(list) {
			return fmt.Errorf("item codes %v are not sorted and unique", list)
		}
		for _, code := range list {
			if i.answers[code] != AnswerDefect {
				return fmt.Errorf("item %q is listed as a defect but was answered %q", code, i.answers[code])
			}
		}
	}
	defects := 0
	for a := range maps.Values(i.answers) {
		if a == AnswerDefect {
			defects++
		}
	}
	if defects != len(i.failed)+len(i.advisory) || slices.ContainsFunc(i.failed, func(c ItemCode) bool { return slices.Contains(i.advisory, c) }) {
		return fmt.Errorf("%d defects but %d failed and %d advisory items", defects, len(i.failed), len(i.advisory))
	}
	if (i.result == ResultFail) != (len(i.failed) > 0) {
		return fmt.Errorf("result %q with %d failed items", i.result, len(i.failed))
	}
	return nil
}
