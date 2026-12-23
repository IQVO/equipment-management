package inspection_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

func TestPublishStoresTheDefinition(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	if tpl.ID() != "pre-use-reach" || tpl.Version() != 2 || tpl.Title() != "Reach truck pre-use check" || !tpl.PublishedAt().Equal(t0) {
		t.Fatalf("template = %s v%d %q at %v", tpl.ID(), tpl.Version(), tpl.Title(), tpl.PublishedAt())
	}
	if !reflect.DeepEqual(tpl.Items(), checklist().Items) {
		t.Fatalf("items = %+v", tpl.Items())
	}
	item, ok := tpl.Item("horn")
	if !ok || !item.Required || !item.AllowNotApplicable || item.Text != "Horn sounds" {
		t.Fatalf("Item(horn) = %+v, %v", item, ok)
	}
	if _, ok := tpl.Item("wheels"); ok {
		t.Fatal("Item found a code the template does not list")
	}
}

func TestPublishTrimsAndKeepsTheAuthorsOrder(t *testing.T) {
	def := checklist()
	def.Title = "  Reach truck pre-use check \t"
	def.Items = []inspection.Item{{Code: "z", Text: " last in the alphabet "}, {Code: "a", Text: "first in the alphabet"}}
	tpl := mustTemplate(t, def)
	if tpl.Title() != "Reach truck pre-use check" || tpl.Items()[0].Code != "z" || tpl.Items()[0].Text != "last in the alphabet" {
		t.Fatalf("template = %q %+v", tpl.Title(), tpl.Items())
	}
}

func TestPublishNormalisesThePublicationInstantToUTC(t *testing.T) {
	zone := time.FixedZone("x", -3*3600)
	tpl, err := inspection.Publish(t0.In(zone), checklist(), true)
	if err != nil || tpl.PublishedAt().Location() != time.UTC || !tpl.PublishedAt().Equal(t0) {
		t.Fatalf("PublishedAt = %v, %v", tpl.PublishedAt(), err)
	}
}

func TestPublishRefusals(t *testing.T) {
	manyItems := func(n int) []inspection.Item {
		items := make([]inspection.Item, n)
		for i := range items {
			items[i] = inspection.Item{Code: inspection.ItemCode(fmt.Sprintf("item-%d", i)), Text: "text"}
		}
		return items
	}
	cases := map[string]func(*inspection.TemplateDefinition){
		"bad id":                func(d *inspection.TemplateDefinition) { d.ID = "Pre Use" },
		"empty id":              func(d *inspection.TemplateDefinition) { d.ID = "" },
		"version zero":          func(d *inspection.TemplateDefinition) { d.Version = 0 },
		"version negative":      func(d *inspection.TemplateDefinition) { d.Version = -1 },
		"blank title":           func(d *inspection.TemplateDefinition) { d.Title = "  " },
		"title with control":    func(d *inspection.TemplateDefinition) { d.Title = "a\x00b" },
		"title not utf-8":       func(d *inspection.TemplateDefinition) { d.Title = "a\xffb" },
		"title of 81":           func(d *inspection.TemplateDefinition) { d.Title = strings.Repeat("x", 81) },
		"no items":              func(d *inspection.TemplateDefinition) { d.Items = nil },
		"61 items":              func(d *inspection.TemplateDefinition) { d.Items = manyItems(61) },
		"bad item code":         func(d *inspection.TemplateDefinition) { d.Items[0].Code = "Brakes" },
		"duplicate item code":   func(d *inspection.TemplateDefinition) { d.Items[1].Code = d.Items[0].Code },
		"blank item text":       func(d *inspection.TemplateDefinition) { d.Items[0].Text = "" },
		"item text of 201":      func(d *inspection.TemplateDefinition) { d.Items[0].Text = strings.Repeat("x", 201) },
		"item text with a tab":  func(d *inspection.TemplateDefinition) { d.Items[0].Text = "a\tb" },
		"item text not utf-8":   func(d *inspection.TemplateDefinition) { d.Items[0].Text = "\xff" },
		"item with only spaces": func(d *inspection.TemplateDefinition) { d.Items[0].Text = " \u00a0 " },
	}
	for name, mutate := range cases {
		def := checklist()
		def.Items = append([]inspection.Item(nil), def.Items...)
		mutate(&def)
		if _, err := inspection.Publish(t0, def, true); !errors.Is(err, inspection.ErrInvalidTemplate) {
			t.Errorf("%s: err = %v, want ErrInvalidTemplate", name, err)
		}
	}
	if _, err := inspection.Publish(time.Time{}, checklist(), true); !errors.Is(err, inspection.ErrInvalidTemplate) {
		t.Errorf("zero publication time: err = %v", err)
	}
}

func TestPublishBoundsAreInclusive(t *testing.T) {
	def := checklist()
	def.Title = strings.Repeat("\u00e9", 80) // 80 characters, 160 bytes: the limit counts characters
	def.Items = nil
	for i := range 60 {
		def.Items = append(def.Items, inspection.Item{Code: inspection.ItemCode(fmt.Sprintf("i%d", i)), Text: strings.Repeat("\u00e9", 200)})
	}
	if _, err := inspection.Publish(t0, def, true); err != nil {
		t.Fatalf("the largest valid template was refused: %v", err)
	}
}

func TestPublishVersionGap(t *testing.T) {
	def := checklist()
	if _, err := inspection.Publish(t0, def, false); !errors.Is(err, inspection.ErrTemplateVersionGap) {
		t.Fatalf("version 2 with no version 1: err = %v, want ErrTemplateVersionGap", err)
	}
	if _, err := inspection.Publish(t0, def, true); err != nil {
		t.Fatalf("version 2 with version 1 present: %v", err)
	}
	def.Version = 1
	if _, err := inspection.Publish(t0, def, false); err != nil {
		t.Fatalf("version 1 needs no predecessor: %v", err)
	}
	// An invalid definition is ErrInvalidTemplate even when the predecessor is missing: the request is wrong first.
	def.Version, def.Title = 2, ""
	if _, err := inspection.Publish(t0, def, false); errors.Is(err, inspection.ErrTemplateVersionGap) || !errors.Is(err, inspection.ErrInvalidTemplate) {
		t.Fatalf("invalid and gapped: err = %v, want ErrInvalidTemplate only", err)
	}
}

func TestTemplateIsImmutable(t *testing.T) {
	def := checklist()
	tpl := mustTemplate(t, def)
	def.Items[0].Text = "changed through the definition"
	got := tpl.Items()
	got[0].Text = "changed through the copy"
	if tpl.Items()[0].Text != "Service brake holds on a slope" {
		t.Fatalf("a template changed through a slice it shares: %+v", tpl.Items())
	}
	snap := tpl.Snapshot()
	snap.Items[0].Text = "changed through the snapshot"
	if tpl.Items()[0].Text != "Service brake holds on a slope" {
		t.Fatal("a template changed through its snapshot")
	}
}

func TestReconcile(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	same := mustTemplate(t, checklist())
	if created, err := tpl.Reconcile(nil); !created || err != nil {
		t.Errorf("no existing version: created = %v, err = %v", created, err)
	}
	if created, err := tpl.Reconcile(same); created || err != nil {
		t.Errorf("same content: created = %v, err = %v; want a repeat (200)", created, err)
	}
	for name, mutate := range map[string]func(*inspection.TemplateDefinition){
		"title":      func(d *inspection.TemplateDefinition) { d.Title = "Another title" },
		"item text":  func(d *inspection.TemplateDefinition) { d.Items[3].Text = "Mirror is clean and adjusted" },
		"required":   func(d *inspection.TemplateDefinition) { d.Items[3].Required = true },
		"allow N/A":  func(d *inspection.TemplateDefinition) { d.Items[3].AllowNotApplicable = true },
		"item code":  func(d *inspection.TemplateDefinition) { d.Items[3].Code = "mirrors" },
		"item order": func(d *inspection.TemplateDefinition) { d.Items[0], d.Items[1] = d.Items[1], d.Items[0] },
		"item count": func(d *inspection.TemplateDefinition) { d.Items = d.Items[:3] },
	} {
		def := checklist()
		def.Items = append([]inspection.Item(nil), def.Items...)
		mutate(&def)
		other := mustTemplate(t, def)
		if _, err := other.Reconcile(tpl); !errors.Is(err, inspection.ErrTemplateVersionImmutable) {
			t.Errorf("%s changed: err = %v, want ErrTemplateVersionImmutable", name, err)
		}
	}
	later := checklist()
	later.Version = 3
	if _, err := mustTemplate(t, later).Reconcile(tpl); !errors.Is(err, inspection.ErrTemplateMismatch) {
		t.Errorf("another version: err = %v, want ErrTemplateMismatch", err)
	}
	otherID := checklist()
	otherID.ID = "pre-use-forklift"
	if _, err := mustTemplate(t, otherID).Reconcile(tpl); !errors.Is(err, inspection.ErrTemplateMismatch) {
		t.Errorf("another id: err = %v, want ErrTemplateMismatch", err)
	}
	// Publication time is not content: a republication later is still a repeat.
	later2, _ := inspection.Publish(t0.Add(time.Hour), checklist(), true)
	if created, err := later2.Reconcile(tpl); created || err != nil {
		t.Errorf("same content published later: created = %v, err = %v", created, err)
	}
}

func TestTemplateSnapshotRoundTrip(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	snap := tpl.Snapshot()
	want := inspection.TemplateSnapshot{
		ID: "pre-use-reach", Version: 2, Title: "Reach truck pre-use check", PublishedAt: t0,
		Items: []inspection.ItemSnapshot{
			{Code: "brakes", Text: "Service brake holds on a slope", Required: true},
			{Code: "horn", Text: "Horn sounds", Required: true, AllowNotApplicable: true},
			{Code: "lights", Text: "Work lights work", AllowNotApplicable: true},
			{Code: "mirror", Text: "Mirror is clean"},
		},
	}
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot = %+v, want %+v", snap, want)
	}
	back, err := inspection.RestoreTemplate(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("restore = %+v, %v", back, err)
	}
}

func TestRestoreTemplateRefusesABrokenRecord(t *testing.T) {
	base := mustTemplate(t, checklist()).Snapshot()
	cases := map[string]func(*inspection.TemplateSnapshot){
		"bad id":              func(s *inspection.TemplateSnapshot) { s.ID = "X" },
		"version zero":        func(s *inspection.TemplateSnapshot) { s.Version = 0 },
		"empty title":         func(s *inspection.TemplateSnapshot) { s.Title = "" },
		"untrimmed title":     func(s *inspection.TemplateSnapshot) { s.Title = " " + s.Title },
		"untrimmed item text": func(s *inspection.TemplateSnapshot) { s.Items[0].Text += " " },
		"no items":            func(s *inspection.TemplateSnapshot) { s.Items = nil },
		"duplicate code":      func(s *inspection.TemplateSnapshot) { s.Items[1].Code = s.Items[0].Code },
		"no publication time": func(s *inspection.TemplateSnapshot) { s.PublishedAt = time.Time{} },
	}
	for name, mutate := range cases {
		snap := base
		snap.Items = append([]inspection.ItemSnapshot(nil), base.Items...)
		mutate(&snap)
		if _, err := inspection.RestoreTemplate(snap); !errors.Is(err, inspection.ErrInvalidSnapshot) {
			t.Errorf("%s: err = %v, want ErrInvalidSnapshot", name, err)
		}
	}
}

// TestPublishSmallestTemplate: the lower bounds are inclusive. One item and version 1 are a template.
func TestPublishSmallestTemplate(t *testing.T) {
	def := inspection.TemplateDefinition{ID: "a", Version: 1, Title: "T", Items: []inspection.Item{{Code: "a", Text: "x"}}}
	tpl, err := inspection.Publish(t0, def, false)
	if err != nil || tpl.Version() != 1 || len(tpl.Items()) != 1 {
		t.Fatalf("Publish = %v, %v", tpl, err)
	}
	if _, err := inspection.RestoreTemplate(tpl.Snapshot()); err != nil {
		t.Fatalf("the smallest template does not restore: %v", err)
	}
}
