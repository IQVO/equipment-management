package usecases_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func TestPublishTemplateVersions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.clock.Set(t0.Add(time.Hour))
	first, err := f.svc.PublishTemplate(ctx, checklist(1))
	if err != nil || !first.Created {
		t.Fatalf("version 1 = %+v, %v", first, err)
	}
	want := views.TemplateView{ID: "pre-use", Version: 1, Title: "Pre-use check", PublishedAt: t0.Add(time.Hour), Items: []views.ItemView{
		{Code: "horn", Text: "The horn sounds", Required: true},
		{Code: "brakes", Text: "The brakes hold", Required: true, AllowNotApplicable: true},
		{Code: "mirror", Text: "The mirror is clean", AllowNotApplicable: true},
	}}
	if !reflect.DeepEqual(first.Template, want) {
		t.Fatalf("template = %+v, want %+v (the author's order and flags)", first.Template, want)
	}
	f.clock.Set(t0.Add(5 * time.Hour))
	again, err := f.svc.PublishTemplate(ctx, checklist(1))
	if err != nil || again.Created || !again.Template.PublishedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("a repeat = %+v, %v; want the stored version, not created", again, err)
	}
	second, err := f.svc.PublishTemplate(ctx, checklist(2))
	if err != nil || !second.Created || second.Template.Version != 2 {
		t.Fatalf("version 2 = %+v, %v", second, err)
	}
	sameStrings(t, "events", f.events(), nil)
}

func TestPublishTemplateRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, err := f.svc.PublishTemplate(ctx, checklist(1))
	f.must(err)
	other := checklist(1)
	other.Items[2].Required = true
	noItems := checklist(2)
	noItems.Items = nil
	badID := checklist(2)
	badID.ID = "Not An Id"
	badItem := checklist(2)
	badItem.Items[0].Code = "Horn!"
	for _, c := range []struct {
		name string
		in   usecases.TemplateInput
		is   error
		slug string
	}{
		{"other content under a published version", other, inspection.ErrTemplateVersionImmutable, "template-version-immutable"},
		{"a version with no predecessor", checklist(3), inspection.ErrTemplateVersionGap, "template-version-gap"},
		{"no items", noItems, inspection.ErrInvalidTemplate, "invalid-template"},
		{"bad id", badID, shared.ErrInvalidTemplateID, "invalid-template"},
		{"bad item code", badItem, inspection.ErrInvalidItemCode, "invalid-template"},
		{"version zero", checklist(0), inspection.ErrInvalidTemplate, "invalid-template"},
	} {
		_, err := f.svc.PublishTemplate(ctx, c.in)
		isErr(t, c.name, err, c.is)
		wantSlug(t, c.name, err, c.slug)
	}
	if _, err := f.svc.GetTemplate(ctx, "pre-use", 2); err == nil {
		t.Fatal("a refused publication stored a version")
	}
}

func TestGetTemplateAndLatest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, v := range []int{1, 2, 3} {
		_, err := f.svc.PublishTemplate(ctx, checklist(v))
		f.must(err)
	}
	if got, err := f.svc.GetTemplate(ctx, "pre-use", 2); err != nil || got.Version != 2 {
		t.Fatalf("GetTemplate(2) = %+v, %v", got, err)
	}
	if got, err := f.svc.GetLatestTemplate(ctx, "pre-use"); err != nil || got.Version != 3 {
		t.Fatalf("GetLatestTemplate = %+v, %v", got, err)
	}
	for name, get := range map[string]func() error{
		"missing version": func() error { _, err := f.svc.GetTemplate(ctx, "pre-use", 4); return err },
		"version zero":    func() error { _, err := f.svc.GetTemplate(ctx, "pre-use", 0); return err },
		"missing id":      func() error { _, err := f.svc.GetLatestTemplate(ctx, "other"); return err },
	} {
		err := get()
		isErr(t, name, err, ports.ErrNotFound)
		wantSlug(t, name, err, "not-found")
	}
	if _, err := f.svc.GetLatestTemplate(ctx, "Not An Id"); err == nil || slug(err) != "invalid-template" {
		t.Fatalf("a bad id = %v", err)
	}
}

// The list is one summary per template, the latest version of each, by template id, in pages.
func TestListTemplatesSummarisesTheLatestVersionOfEach(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.clock.Set(t0.Add(time.Hour))
	for _, v := range []int{1, 2} {
		_, err := f.svc.PublishTemplate(ctx, checklist(v))
		f.must(err)
	}
	f.clock.Set(t0.Add(2 * time.Hour))
	lift := checklist(1)
	lift.ID, lift.Title = "lift-check", "Lift check"
	lift.Items = lift.Items[:1]
	_, err := f.svc.PublishTemplate(ctx, lift)
	f.must(err)

	page, err := f.svc.ListTemplates(ctx, usecases.ListTemplatesQuery{})
	want := []views.TemplateSummaryView{
		{ID: "lift-check", LatestVersion: 1, Title: "Lift check", ItemCount: 1, PublishedAt: t0.Add(2 * time.Hour)},
		{ID: "pre-use", LatestVersion: 2, Title: "Pre-use check", ItemCount: 3, PublishedAt: t0.Add(time.Hour)},
	}
	if err != nil || !reflect.DeepEqual(page.Items, want) || page.NextCursor != "" {
		t.Fatalf("ListTemplates = %+v, %v; want %+v on one page", page, err, want)
	}
	first, err := f.svc.ListTemplates(ctx, usecases.ListTemplatesQuery{Limit: 1})
	if err != nil || len(first.Items) != 1 || first.Items[0].ID != "lift-check" || first.NextCursor == "" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	second, err := f.svc.ListTemplates(ctx, usecases.ListTemplatesQuery{Limit: 1, Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].ID != "pre-use" || second.NextCursor != "" {
		t.Fatalf("second page = %+v, %v", second, err)
	}
}

func TestListTemplatesRefusesWhatIsNotAQuery(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for name, q := range map[string]usecases.ListTemplatesQuery{
		"a limit over the maximum": {Limit: 501}, "a limit below one": {Limit: -1}, "a cursor nobody made": {Cursor: "AAAA"},
		"a cursor that is not a template id": {Cursor: paging.Encode("Not An Id")},
	} {
		_, err := f.svc.ListTemplates(ctx, q)
		isErr(t, name, err, usecases.ErrInvalidQuery)
		wantSlug(t, name, err, "invalid-query")
	}
	if page, err := f.svc.ListTemplates(ctx, usecases.ListTemplatesQuery{}); err != nil || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("no template = %+v, %v; want an empty, non-nil list", page, err)
	}
}

func TestCountActiveSessionsCountsEverySite(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if n, err := f.svc.CountActiveSessions(ctx); err != nil || n != 0 {
		t.Fatalf("CountActiveSessions with none = %d, %v", n, err)
	}
	f.withTruckType()
	f.register("RT-01", "reach-truck")
	other, err := f.svc.RegisterUnit(ctx, "WH2", "RT-01", "reach-truck")
	f.must(err)
	first := f.signOn("RT-01")
	_, err = f.svc.SignOn(ctx, usecases.SignOnInput{Site: "WH2", UnitCode: other.Code, AssociateID: "op-wh2"})
	f.must(err)
	if n, err := f.svc.CountActiveSessions(ctx); err != nil || n != 2 {
		t.Fatalf("CountActiveSessions = %d, %v; want 2", n, err)
	}
	_, err = f.svc.SignOff(ctx, first.Session.ID, "")
	f.must(err)
	if n, err := f.svc.CountActiveSessions(ctx); err != nil || n != 1 {
		t.Fatalf("CountActiveSessions after a sign-off = %d, %v; want 1", n, err)
	}
}
