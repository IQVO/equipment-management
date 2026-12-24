package usecases_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// catalogue is the stable contract the REST layer maps: every error a use case can return, the slug it is known by
// and whether a replay of the same request can only get the same answer (final) or may succeed later.
var catalogue = []struct {
	err   error
	slug  string
	final bool
}{
	{usecases.ErrTypeAlreadyDefined, "type-already-defined", true},
	{equipment.ErrInvalidType, "invalid-type", true},
	{shared.ErrInvalidTypeCode, "invalid-type", true},
	{shared.ErrInvalidQualificationName, "invalid-type", true},
	{equipment.ErrInvalidCapabilities, "invalid-capability", true},
	{shared.ErrInvalidCapability, "invalid-capability", true},
	{equipment.ErrInvalidLimits, "invalid-limits", true},
	{usecases.ErrUnknownTemplate, "unknown-template", true},
	{ports.ErrNotFound, "not-found", false},
	{shared.ErrInvalidInspectionID, "not-found", false},
	{usecases.ErrTypeNotFound, "type-not-found", false},
	{repository.ErrConcurrentUpdate, "concurrent-update", false},
	{equipment.ErrTypeHasUnits, "type-has-units", true},
	{equipment.ErrNoChange, "no-change", false},
	{repository.ErrUnitAlreadyRegistered, "unit-already-registered", true},
	{shared.ErrInvalidUnitCode, "invalid-unit", true},
	{shared.ErrInvalidSiteCode, "invalid-unit", true},
	{shared.ErrInvalidUnitID, "invalid-unit", true},
	{equipment.ErrInvalidReason, "unknown-out-of-service-reason", true},
	{equipment.ErrAlreadyOutOfService, "already-out-of-service", false},
	{equipment.ErrNotOutOfService, "not-out-of-service", false},
	{equipment.ErrIllegalTransition, "illegal-transition", false},
	{usecases.ErrUnitInUse, "unit-in-use", false},
	{usecases.ErrUnitOutOfService, "unit-out-of-service", false},
	{usecases.ErrUnitNotAvailable, "unit-not-available", false},
	{usecases.ErrInspectionNotRequired, "inspection-not-required", false},
	{usecases.ErrTemplateVersionStale, "template-version-stale", false},
	{inspection.ErrTemplateVersionImmutable, "template-version-immutable", true},
	{inspection.ErrTemplateVersionGap, "template-version-gap", false},
	{inspection.ErrInvalidTemplate, "invalid-template", true},
	{inspection.ErrInvalidItemCode, "invalid-template", true},
	{shared.ErrInvalidTemplateID, "invalid-template", true},
	{inspection.ErrRequiredItemUnanswered, "required-item-unanswered", true},
	{inspection.ErrUnknownItem, "unknown-item", true},
	{inspection.ErrNotApplicableNotAllowed, "not-applicable-not-allowed", true},
	{inspection.ErrInvalidAnswer, "invalid-answer", true},
	{shared.ErrInvalidAssociateID, "invalid-associate-id", true},
	{inspection.ErrInvalidInspection, "invalid-inspection", true},
	{usecases.ErrInvalidQuery, "invalid-query", true},
	// The nine refusals of a sign-on, one slug each; every one depends on state that can change, so a replay may
	// succeed later.
	{session.ErrUnitNotFound, "not-found", false},
	{session.ErrUnitOutOfService, "unit-out-of-service", false},
	{session.ErrUnitInUse, "unit-in-use", false},
	{session.ErrUnitNotAvailable, "unit-not-available", false},
	{session.ErrInspectionRequired, "inspection-required", false},
	{session.ErrAssociateAlreadySignedOn, "associate-already-signed-on", false},
	{session.ErrLicenceMissing, "licence-missing", false},
	{session.ErrLicenceExpired, "licence-expired", false},
	{session.ErrLicenceNotYetValid, "licence-not-yet-valid", false},
	{shared.ErrInvalidStationID, "invalid-station-id", true},
	{shared.ErrInvalidSessionID, "not-found", false},
	{usecases.ErrNoActiveSession, "no-active-session", false},
	{usecases.ErrInvalidReasonCode, "invalid-reason-code", true},
	{session.ErrInvalidReason, "invalid-reason-code", true},
	{policy.ErrInvalidPolicy, "invalid-policy", true},
	{policy.ErrLicenceFeedNotLive, "licence-feed-not-live", false},
	{licence.ErrInvalidEvent, "invalid-licence-event", true},
}

func TestEveryErrorHasItsSlugAndReplayClass(t *testing.T) {
	for _, c := range catalogue {
		p, ok := usecases.Describe(c.err)
		if !ok || p.Slug != c.slug || p.Final != c.final {
			t.Errorf("Describe(%v) = %+v, %v; want slug %q final %v", c.err, p, ok, c.slug, c.final)
		}
		wrapped := fmt.Errorf("while doing something: %w", c.err)
		if p2, ok := usecases.Describe(wrapped); !ok || p2 != p {
			t.Errorf("Describe(wrapped %v) = %+v, %v; want %+v", c.err, p2, ok, p)
		}
	}
}

// A slug names one replay class, and the catalogue the REST layer reads is exactly the table above.
func TestSlugsAreStableAndOneClassEach(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range catalogue {
		if prev, ok := seen[c.slug]; ok && prev != c.final {
			t.Errorf("the slug %q is both final and retryable", c.slug)
		}
		seen[c.slug] = c.final
	}
	problems := usecases.Problems()
	if len(problems) != len(seen) {
		t.Fatalf("Problems() lists %d slugs, the table has %d", len(problems), len(seen))
	}
	for _, p := range problems {
		if final, ok := seen[p.Slug]; !ok || final != p.Final || p.Slug == "" {
			t.Errorf("Problems() has %+v that the table does not", p)
		}
	}
}

// The more specific slug wins where an error matches two: a missing type is also not-found, an invalid inspection
// that names the associate is the associate's problem.
func TestTheMostSpecificSlugWins(t *testing.T) {
	for _, c := range []struct {
		err  error
		slug string
	}{
		{fmt.Errorf("%w: reach-truck", usecases.ErrTypeNotFound), "type-not-found"},
		{fmt.Errorf("%w: %w", inspection.ErrInvalidInspection, shared.ErrInvalidAssociateID), "invalid-associate-id"},
		{fmt.Errorf("%w: %w", inspection.ErrInvalidInspection, shared.ErrInvalidUnitID), "invalid-unit"},
		{fmt.Errorf("%w: %w", usecases.ErrInvalidQuery, paging.ErrInvalidLimit), "invalid-query"},
		{fmt.Errorf("%w: %w", inspection.ErrInvalidTemplate, shared.ErrInvalidTemplateID), "invalid-template"},
		{fmt.Errorf("%w: %w", licence.ErrInvalidEvent, shared.ErrInvalidAssociateID), "invalid-licence-event"},
		{fmt.Errorf("%w: %w", licence.ErrInvalidEvent, shared.ErrInvalidQualificationName), "invalid-licence-event"},
		{fmt.Errorf("%w: %w", usecases.ErrNoActiveSession, ports.ErrNotFound), "no-active-session"},
		{&session.InspectionRequired{HasPass: true}, "inspection-required"},
	} {
		if p, ok := usecases.Describe(c.err); !ok || p.Slug != c.slug {
			t.Errorf("Describe(%v) = %+v, %v; want %q", c.err, p, ok, c.slug)
		}
	}
	if !errors.Is(usecases.ErrTypeNotFound, ports.ErrNotFound) {
		t.Fatal("a missing type must also be a not-found")
	}
}

// An error the catalogue does not know is not described: it is a failure of this service, not of the request.
func TestAnUnknownErrorHasNoSlug(t *testing.T) {
	for _, err := range []error{
		nil, errors.New("disk on fire"), usecases.ErrInconsistentData, equipment.ErrInvalidSnapshot, session.ErrInconsistentFacts,
		session.ErrEndedBeforeStarted, session.ErrUnitMismatch, licence.ErrKeyMismatch, repository.ErrUnitHasActiveSession, repository.ErrAssociateHasActiveSession,
	} {
		if p, ok := usecases.Describe(err); ok {
			t.Errorf("Describe(%v) = %+v, want none", err, p)
		}
	}
}
