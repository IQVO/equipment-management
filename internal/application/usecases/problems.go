package usecases

import (
	"errors"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Problem is how the REST layer will know a refusal: a stable slug, and whether a replay of the same request can only
// get the same answer (Final) or may succeed later (retryable: the state it depends on can change).
type Problem struct {
	Slug  string
	Final bool
}

// catalogue maps every error a use case can return to its problem. The first entry an error matches decides, so an
// error that matches two is listed under the more specific one first (a missing type before a missing record, an
// already-out-of-service refusal before an illegal transition, the associate before an invalid inspection, a
// licence event before the associate or qualification it names).
var catalogue = []struct {
	err error
	Problem
}{
	{ErrTypeAlreadyDefined, Problem{"type-already-defined", true}},
	{ErrTypeNotFound, Problem{"type-not-found", false}},
	{ErrNoActiveSession, Problem{"no-active-session", false}},
	{ports.ErrNotFound, Problem{"not-found", false}},
	{session.ErrUnitNotFound, Problem{"not-found", false}},
	{shared.ErrInvalidInspectionID, Problem{"not-found", false}},
	{shared.ErrInvalidSessionID, Problem{"not-found", false}},
	{repository.ErrConcurrentUpdate, Problem{"concurrent-update", false}},
	{equipment.ErrInvalidType, Problem{"invalid-type", true}},
	{licence.ErrInvalidEvent, Problem{"invalid-licence-event", true}},
	{shared.ErrInvalidTypeCode, Problem{"invalid-type", true}},
	{shared.ErrInvalidQualificationName, Problem{"invalid-type", true}},
	{equipment.ErrInvalidCapabilities, Problem{"invalid-capability", true}},
	{shared.ErrInvalidCapability, Problem{"invalid-capability", true}},
	{equipment.ErrInvalidLimits, Problem{"invalid-limits", true}},
	{ErrUnknownTemplate, Problem{"unknown-template", true}},
	{equipment.ErrTypeHasUnits, Problem{"type-has-units", true}},
	{equipment.ErrNoChange, Problem{"no-change", false}},
	{repository.ErrUnitAlreadyRegistered, Problem{"unit-already-registered", true}},
	{shared.ErrInvalidUnitCode, Problem{"invalid-unit", true}},
	{shared.ErrInvalidSiteCode, Problem{"invalid-unit", true}},
	{shared.ErrInvalidUnitID, Problem{"invalid-unit", true}},
	{equipment.ErrInvalidReason, Problem{"unknown-out-of-service-reason", true}},
	{equipment.ErrAlreadyOutOfService, Problem{"already-out-of-service", false}},
	{equipment.ErrNotOutOfService, Problem{"not-out-of-service", false}},
	{equipment.ErrIllegalTransition, Problem{"illegal-transition", false}},
	{ErrUnitInUse, Problem{"unit-in-use", false}},
	{ErrUnitOutOfService, Problem{"unit-out-of-service", false}},
	{ErrUnitNotAvailable, Problem{"unit-not-available", false}},
	{ErrInspectionNotRequired, Problem{"inspection-not-required", false}},
	{ErrTemplateVersionStale, Problem{"template-version-stale", false}},
	{inspection.ErrTemplateVersionImmutable, Problem{"template-version-immutable", true}},
	{inspection.ErrTemplateVersionGap, Problem{"template-version-gap", false}},
	{inspection.ErrInvalidTemplate, Problem{"invalid-template", true}},
	{inspection.ErrInvalidItemCode, Problem{"invalid-template", true}},
	{shared.ErrInvalidTemplateID, Problem{"invalid-template", true}},
	{inspection.ErrRequiredItemUnanswered, Problem{"required-item-unanswered", true}},
	{inspection.ErrUnknownItem, Problem{"unknown-item", true}},
	{inspection.ErrNotApplicableNotAllowed, Problem{"not-applicable-not-allowed", true}},
	{inspection.ErrInvalidAnswer, Problem{"invalid-answer", true}},
	{shared.ErrInvalidAssociateID, Problem{"invalid-associate-id", true}},
	{inspection.ErrInvalidInspection, Problem{"invalid-inspection", true}},
	{ErrInvalidQuery, Problem{"invalid-query", true}},
	{session.ErrUnitOutOfService, Problem{"unit-out-of-service", false}},
	{session.ErrUnitInUse, Problem{"unit-in-use", false}},
	{session.ErrUnitNotAvailable, Problem{"unit-not-available", false}},
	{session.ErrInspectionRequired, Problem{"inspection-required", false}},
	{session.ErrAssociateAlreadySignedOn, Problem{"associate-already-signed-on", false}},
	{session.ErrLicenceMissing, Problem{"licence-missing", false}},
	{session.ErrLicenceExpired, Problem{"licence-expired", false}},
	{session.ErrLicenceNotYetValid, Problem{"licence-not-yet-valid", false}},
	{shared.ErrInvalidStationID, Problem{"invalid-station-id", true}},
	{ErrInvalidReasonCode, Problem{"invalid-reason-code", true}},
	{session.ErrInvalidReason, Problem{"invalid-reason-code", true}},
	{policy.ErrInvalidPolicy, Problem{"invalid-policy", true}},
	{policy.ErrLicenceFeedNotLive, Problem{"licence-feed-not-live", false}},
}

// Describe returns the problem an error is known by, or false for an error that is not the request's fault (a
// failed store, inconsistent data), which the REST layer answers as a server failure.
func Describe(err error) (Problem, bool) {
	for _, c := range catalogue {
		if errors.Is(err, c.err) {
			return c.Problem, true
		}
	}
	return Problem{}, false
}

// Problems returns every distinct problem the use cases can answer with, so the REST layer can check that its
// specification names each slug.
func Problems() []Problem {
	seen := map[string]bool{}
	var out []Problem
	for _, c := range catalogue {
		if !seen[c.Slug] {
			seen[c.Slug] = true
			out = append(out, c.Problem)
		}
	}
	return out
}
