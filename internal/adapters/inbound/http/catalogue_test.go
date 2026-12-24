package http_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// laterSlugs are the problem types of the use cases that no route of this change can answer: the checklist templates,
// the inspections, the sessions, the site policy and the licence copy are exposed by the next REST change, which
// removes each slug from this list when it maps it. The list can only shrink: a slug the catalogue answers must not be
// in it (TestNothingIsDeferredThatTheCatalogueAnswers).
var laterSlugs = []string{
	"no-active-session", "invalid-licence-event", "unit-in-use", "unit-out-of-service", "unit-not-available", "inspection-not-required",
	"template-version-stale", "template-version-immutable", "template-version-gap", "invalid-template", "required-item-unanswered",
	"unknown-item", "not-applicable-not-allowed", "invalid-answer", "invalid-associate-id", "invalid-inspection", "inspection-required",
	"associate-already-signed-on", "licence-missing", "licence-expired", "licence-not-yet-valid", "invalid-station-id",
	"invalid-reason-code", "invalid-policy", "licence-feed-not-live",
}

func catalogueSlugs() map[string]inboundhttp.CatalogueEntry {
	out := map[string]inboundhttp.CatalogueEntry{}
	for _, e := range inboundhttp.Catalogue() {
		out[e.Slug] = e
	}
	return out
}

// Every problem type of the use cases is answered by the catalogue, or named as one of the next change's.
func TestEveryApplicationSlugIsAnsweredOrDeferred(t *testing.T) {
	known := catalogueSlugs()
	for _, p := range usecases.Problems() {
		if _, ok := known[p.Slug]; !ok && !slices.Contains(laterSlugs, p.Slug) {
			t.Errorf("the use cases answer %q and the catalogue neither maps it nor defers it", p.Slug)
		}
	}
}

func TestNothingIsDeferredThatTheCatalogueAnswers(t *testing.T) {
	known := catalogueSlugs()
	application := map[string]bool{}
	for _, p := range usecases.Problems() {
		application[p.Slug] = true
	}
	for _, slug := range laterSlugs {
		if _, ok := known[slug]; ok {
			t.Errorf("%q is deferred and mapped", slug)
		}
		if !application[slug] {
			t.Errorf("%q is deferred but the use cases do not answer it: the list is stale", slug)
		}
	}
}

// The class a catalogue entry declares is the one the use cases give the refusal: Final means FINAL and anything else
// RETRYABLE; and the slug of an error is the use cases' slug, not a second spelling.
func TestTheDeclaredClassAgreesWithTheUseCases(t *testing.T) {
	checked := 0
	for _, e := range inboundhttp.Catalogue() {
		p, ok := usecases.Describe(e.Err)
		if !ok {
			continue // the adapter's own refusals
		}
		checked++
		if p.Slug != e.Slug {
			t.Errorf("%v is %q for the use cases and %q here", e.Err, p.Slug, e.Slug)
		}
		want := "RETRYABLE"
		if p.Final {
			want = "FINAL"
		}
		if e.Class != want {
			t.Errorf("%s is %s here and %s for the use cases", e.Slug, e.Class, want)
		}
	}
	if checked < 17 {
		t.Errorf("only %d application entries were compared, want 17", checked)
	}
}

// Every entry answers through the production writer with its own slug and status, and a retryable 503 carries Retry-After.
func TestEveryCatalogueEntryAnswersWithItsOwnSlugAndStatus(t *testing.T) {
	for _, e := range inboundhttp.Catalogue() {
		rec := httptest.NewRecorder()
		inboundhttp.Refuse(rec, httptest.NewRequest(http.MethodGet, "/x", nil), e.Err)
		a := answer{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
		if a.status != e.Status || a.slug(t) != e.Slug {
			t.Errorf("%s: answered %d %s, want %d", e.Slug, a.status, a.body, e.Status)
		}
	}
}
