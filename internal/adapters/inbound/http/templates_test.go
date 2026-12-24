package http_test

import (
	"strings"
	"testing"
	"time"
)

func TestPublishAndReadAChecklistVersion(t *testing.T) {
	f := newFixture(t)
	a := f.publishChecklist(1)
	m := a.json(t)
	if a.status != 201 || a.header.Get("Location") != "/equipment-checklist-templates/pre-use/versions/1" {
		t.Fatalf("publish = %d %v %s", a.status, a.header, a.body)
	}
	wantMembers(t, m, map[string]any{"template_id": "pre-use", "version": float64(1), "title": "Pre-use check", "published_at": "2026-12-20T12:00:00Z"})
	items := m["items"].([]any)
	first := items[0].(map[string]any)
	if len(items) != 3 || first["item_code"] != "horn" || first["text"] != "The horn sounds" || first["required"] != true || first["allow_not_applicable"] != false {
		t.Fatalf("items = %v (the author's order and flags)", items)
	}
	// The same content again, even under a new key and at a later instant, is the stored version: 200, no new row.
	f.clock.Advance(time.Hour)
	again := f.publishChecklist(1)
	if again.status != 200 || string(again.body) != string(a.body) || again.header.Get("Location") != "" {
		t.Fatalf("repeat = %d %s, want 200 and the stored version (%s)", again.status, again.body, a.body)
	}
	for _, target := range []string{"/equipment-checklist-templates/pre-use", templatePath("pre-use", 1)} {
		if got := f.get(target); got.status != 200 || string(got.body) != string(a.body) {
			t.Fatalf("GET %s = %d %s, want %s", target, got.status, got.body, a.body)
		}
	}
}

func TestTheLatestVersionIsTheHighestOnePublished(t *testing.T) {
	f := newFixture(t)
	for v := 1; v <= 3; v++ {
		if a := f.publishChecklist(v); a.status != 201 {
			t.Fatalf("publish %d = %d %s", v, a.status, a.body)
		}
	}
	if got := f.get("/equipment-checklist-templates/pre-use").json(t)["version"]; got != float64(3) {
		t.Fatalf("latest = %v, want 3", got)
	}
	if got := f.get(templatePath("pre-use", 2)).json(t)["version"]; got != float64(2) {
		t.Fatalf("version 2 = %v", got)
	}
}

func TestListTemplatesPagesTheLatestVersionOfEachById(t *testing.T) {
	f := newFixture(t)
	f.publishChecklist(1)
	f.publishChecklist(2)
	for _, id := range []string{"lift-check", "a-check", "z-check"} {
		if a := f.put(templatePath(id, 1), `{"title":"`+id+`","items":[{"item_code":"horn","text":"Horn","required":true}]}`); a.status != 201 {
			t.Fatalf("publish %s = %d %s", id, a.status, a.body)
		}
	}
	all := f.get("/equipment-checklist-templates")
	if got := pageMembers(t, all, "template_id"); got != "a-check,lift-check,pre-use,z-check" {
		t.Fatalf("ids = %s", got)
	}
	if got := pageMembers(t, all, "latest_version"); got != "1,1,2,1" {
		t.Fatalf("latest versions = %s", got)
	}
	first := all.json(t)["items"].([]any)[2].(map[string]any)
	if first["title"] != "Pre-use check" || first["item_count"] != float64(3) || first["published_at"] != "2026-12-20T12:00:00Z" {
		t.Fatalf("summary = %v", first)
	}
	if _, has := first["items"]; has {
		t.Fatalf("a summary carries no items: %v", first)
	}
	page := f.get("/equipment-checklist-templates?limit=3")
	cursor, _ := page.json(t)["nextCursor"].(string)
	if pageMembers(t, page, "template_id") != "a-check,lift-check,pre-use" || cursor == "" {
		t.Fatalf("first page = %s", page.body)
	}
	if got := pageMembers(t, f.get("/equipment-checklist-templates?limit=3&cursor="+cursor), "template_id"); got != "z-check" {
		t.Fatalf("second page = %s", got)
	}
}

func TestEveryRefusalOfTheTemplateRoutes(t *testing.T) {
	f := newFixture(t)
	f.publishChecklist(1)
	other := strings.Replace(checklistBody, `"required":true},`, `"required":false},`, 1)
	for _, tc := range []struct {
		name, method, target, body string
		status                     int
		slug                       string
	}{
		{"other content under a published version", "PUT", templatePath("pre-use", 1), other, 409, "template-version-immutable"},
		{"a version with no predecessor", "PUT", templatePath("pre-use", 3), checklistBody, 409, "template-version-gap"},
		{"a first version of another id that is not 1", "PUT", templatePath("fresh", 2), checklistBody, 409, "template-version-gap"},
		{"no items", "PUT", templatePath("fresh", 1), `{"title":"T","items":[]}`, 422, "invalid-template"},
		{"no title", "PUT", templatePath("fresh", 1), `{"title":"","items":[{"item_code":"horn","text":"Horn"}]}`, 422, "invalid-template"},
		{"a bad item code", "PUT", templatePath("fresh", 1), `{"title":"T","items":[{"item_code":"Horn!","text":"Horn"}]}`, 422, "invalid-template"},
		{"the same item code twice", "PUT", templatePath("fresh", 1), `{"title":"T","items":[{"item_code":"horn","text":"Horn"},{"item_code":"horn","text":"Again"}]}`, 422, "invalid-template"},
		{"an item that is neither required nor optional text", "PUT", templatePath("fresh", 1), `{"title":"T","items":[{"item_code":"horn","text":""}]}`, 422, "invalid-template"},
		{"a body with no items member", "PUT", templatePath("fresh", 1), `{"title":"T"}`, 422, "invalid-template"},
		{"a member the schema does not name", "PUT", templatePath("fresh", 1), `{"title":"T","items":[{"item_code":"horn","text":"Horn","note":"x"}]}`, 400, "malformed-request-body"},
		{"a bad template id", "PUT", templatePath("Bad_Id", 1), checklistBody, 400, "invalid-path-parameter"},
		{"version zero", "PUT", "/equipment-checklist-templates/pre-use/versions/0", checklistBody, 400, "invalid-path-parameter"},
		{"a version that is not a number", "PUT", "/equipment-checklist-templates/pre-use/versions/two", checklistBody, 400, "invalid-path-parameter"},
		{"a version with a sign", "PUT", "/equipment-checklist-templates/pre-use/versions/+1", checklistBody, 400, "invalid-path-parameter"},
		{"a version beyond the int4 range", "PUT", "/equipment-checklist-templates/pre-use/versions/2147483648", checklistBody, 400, "invalid-path-parameter"},
		{"read a template that is not published", "GET", "/equipment-checklist-templates/ghost", ``, 404, "not-found"},
		{"read a version that is not published", "GET", templatePath("pre-use", 2), ``, 404, "not-found"},
		{"read a bad id", "GET", "/equipment-checklist-templates/Bad_Id", ``, 400, "invalid-path-parameter"},
		{"read version zero", "GET", "/equipment-checklist-templates/pre-use/versions/0", ``, 400, "invalid-path-parameter"},
		{"list an unknown parameter", "GET", "/equipment-checklist-templates?kind=x", ``, 400, "unknown-query-parameter"},
		{"list a limit of zero", "GET", "/equipment-checklist-templates?limit=0", ``, 400, "invalid-query"},
		{"list a cursor nobody made", "GET", "/equipment-checklist-templates?cursor=AAAA", ``, 400, "invalid-query"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			var a answer
			switch tc.method {
			case "GET":
				a = f.get(tc.target)
			default:
				a = f.put(tc.target, tc.body)
			}
			if a.status != tc.status || a.slug(t) != tc.slug {
				t.Fatalf("%s %s = %d %s, want %d %s", tc.method, tc.target, a.status, a.body, tc.status, tc.slug)
			}
		})
	}
	if a := f.get(templatePath("fresh", 1)); a.status != 404 {
		t.Fatalf("a refused publication stored a version: %d", a.status)
	}
}

// The replay classes: a refusal that only the request and the immutable version decide is FINAL (the same key replays
// it), and a refusal a later publication can lift is RETRYABLE (the key is released).
func TestTemplateRefusalsReplayByTheirClass(t *testing.T) {
	f := newFixture(t)
	f.publishChecklist(1)
	other := strings.Replace(checklistBody, `"required":true},`, `"required":false},`, 1)

	final := f.withKey("PUT", templatePath("pre-use", 1), other, "tpl-final")
	again := f.withKey("PUT", templatePath("pre-use", 1), other, "tpl-final")
	if final.status != 409 || again.status != 409 || again.header.Get("Idempotency-Replayed") != "true" || string(again.body) != string(final.body) {
		t.Fatalf("FINAL refusal: first %d, replay %d %v", final.status, again.status, again.header)
	}
	f.retryableGapIsReleased()
	f.successReplaysAndAKeyIsNotReused()
	if got := strings.Join(f.store.EventNames(), ","); got != "" {
		t.Fatalf("publishing a checklist raised events: %s", got)
	}
}

// retryableGapIsReleased: a refusal a later publication lifts is not stored; its key runs again afterwards.
func (f *fixture) retryableGapIsReleased() {
	t := f.t
	gap := f.withKey("PUT", templatePath("pre-use", 3), checklistBody, "tpl-gap")
	if gap.status != 409 || gap.slug(t) != "template-version-gap" {
		t.Fatalf("gap = %d %s", gap.status, gap.body)
	}
	if a := f.publishChecklist(2); a.status != 201 {
		t.Fatalf("publish 2 = %d %s", a.status, a.body)
	}
	// The key of the refused version 3 was released: the same request, the same key, now runs and is created.
	if retry := f.withKey("PUT", templatePath("pre-use", 3), checklistBody, "tpl-gap"); retry.status != 201 || retry.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("RETRYABLE refusal was stored: retry = %d %s", retry.status, retry.body)
	}
}

// successReplaysAndAKeyIsNotReused: a success replays byte for byte, and the same key for another version is a reuse.
func (f *fixture) successReplaysAndAKeyIsNotReused() {
	t := f.t
	first := f.withKey("PUT", templatePath("fresh", 1), checklistBody, "tpl-ok")
	replay := f.withKey("PUT", templatePath("fresh", 1), checklistBody, "tpl-ok")
	if first.status != 201 || replay.status != 201 || replay.header.Get("Idempotency-Replayed") != "true" || string(replay.body) != string(first.body) {
		t.Fatalf("success replay: %d then %d %v", first.status, replay.status, replay.header)
	}
	if reused := f.withKey("PUT", templatePath("fresh", 2), checklistBody, "tpl-ok"); reused.status != 409 || reused.slug(t) != "idempotency-key-reused" {
		t.Fatalf("a key for another request = %d %s", reused.status, reused.body)
	}
}

func TestAPublishWithoutAKeyIsRefused(t *testing.T) {
	f := newFixture(t)
	if a := f.do("PUT", templatePath("pre-use", 1), checklistBody); a.status != 400 || a.slug(t) != "idempotency-key-required" {
		t.Fatalf("no key = %d %s", a.status, a.body)
	}
}
