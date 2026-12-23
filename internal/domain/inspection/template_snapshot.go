package inspection

import (
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// ItemSnapshot is the persisted form of an Item.
type ItemSnapshot struct {
	Code               string
	Text               string
	Required           bool
	AllowNotApplicable bool
}

// TemplateSnapshot is the persisted form of a Template.
type TemplateSnapshot struct {
	ID          string
	Version     int
	Title       string
	Items       []ItemSnapshot
	PublishedAt time.Time
}

// Snapshot returns the persisted form of the template.
func (t *Template) Snapshot() TemplateSnapshot {
	items := make([]ItemSnapshot, len(t.def.Items))
	for i, it := range t.def.Items {
		items[i] = ItemSnapshot{Code: it.Code.String(), Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	return TemplateSnapshot{ID: t.def.ID.String(), Version: t.def.Version, Title: t.def.Title, Items: items, PublishedAt: t.publishedAt}
}

// RestoreTemplate rebuilds a template from its snapshot and re-checks every invariant, including that the stored
// text is already in its trimmed form; any broken invariant is ErrInvalidSnapshot wrapping the cause.
func RestoreTemplate(s TemplateSnapshot) (*Template, error) {
	def := TemplateDefinition{ID: shared.TemplateID(s.ID), Version: s.Version, Title: s.Title, Items: make([]Item, len(s.Items))}
	for i, it := range s.Items {
		def.Items[i] = Item{Code: ItemCode(it.Code), Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	stored, err := normalise(def)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSnapshot, err)
	}
	t := &Template{def: stored, publishedAt: s.PublishedAt}
	if s.PublishedAt.IsZero() || !t.SameContent(&Template{def: def}) {
		return nil, fmt.Errorf("%w: the publication time is missing or the text is not trimmed", ErrInvalidSnapshot)
	}
	return t, nil
}
