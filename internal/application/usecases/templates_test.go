package usecases_test

import (
	"context"
	"reflect"
	"testing"
	"time"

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
