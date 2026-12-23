package inspection

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

const (
	maxTitleLength    = 80
	maxItemTextLength = 200
	maxItems          = 60
)

// Item is one line of a checklist. Text is the author's wording and is never operator input.
type Item struct {
	Code ItemCode
	Text string
	// Required: the item must be answered, and a DEFECT on it fails the inspection.
	Required bool
	// AllowNotApplicable: the item may be answered NOT_APPLICABLE, whether it is required or not.
	AllowNotApplicable bool
}

// TemplateDefinition is everything an author gives a template. ID and Version are its identity.
type TemplateDefinition struct {
	ID      shared.TemplateID
	Version int
	Title   string
	Items   []Item
}

// Template is one version of a checklist. A published (id, version) never changes: a change is a new version.
type Template struct {
	def         TemplateDefinition // stored form: see normalise
	publishedAt time.Time
}

// Publish validates a definition and returns the template as of now. previousExists says whether version-1 of the
// same id is published; the caller knows, the template does not. A version above 1 needs its predecessor.
func Publish(now time.Time, def TemplateDefinition, previousExists bool) (*Template, error) {
	stored, err := normalise(def)
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		return nil, fmt.Errorf("%w: the publication time is required", ErrInvalidTemplate)
	}
	if stored.Version > 1 && !previousExists {
		return nil, fmt.Errorf("%w: version %d of %s", ErrTemplateVersionGap, stored.Version, stored.ID)
	}
	return &Template{def: stored, publishedAt: now.UTC()}, nil
}

// normalise checks a definition and returns it in its stored form: the title and the item texts trimmed and the
// items copied, in the author's order.
func normalise(def TemplateDefinition) (TemplateDefinition, error) {
	if !def.ID.Valid() {
		return TemplateDefinition{}, fmt.Errorf("%w: %w", ErrInvalidTemplate, shared.ErrInvalidTemplateID)
	}
	if def.Version < 1 {
		return TemplateDefinition{}, fmt.Errorf("%w: version must be 1 or more", ErrInvalidTemplate)
	}
	def.Title = strings.TrimSpace(def.Title)
	if !validText(def.Title, maxTitleLength) {
		return TemplateDefinition{}, fmt.Errorf("%w: title must be 1..%d characters of valid UTF-8 without control characters", ErrInvalidTemplate, maxTitleLength)
	}
	if len(def.Items) < 1 || len(def.Items) > maxItems {
		return TemplateDefinition{}, fmt.Errorf("%w: a template has 1..%d items", ErrInvalidTemplate, maxItems)
	}
	items := slices.Clone(def.Items)
	seen := make(map[ItemCode]bool, len(items))
	for i := range items {
		items[i].Text = strings.TrimSpace(items[i].Text)
		if err := checkItem(items[i], seen); err != nil {
			return TemplateDefinition{}, fmt.Errorf("%w: %w", ErrInvalidTemplate, err)
		}
		seen[items[i].Code] = true
	}
	def.Items = items
	return def, nil
}

func checkItem(it Item, seen map[ItemCode]bool) error {
	switch {
	case !it.Code.Valid():
		return fmt.Errorf("item %q: %w", it.Code, ErrInvalidItemCode)
	case seen[it.Code]:
		return fmt.Errorf("item %q is listed twice", it.Code)
	case !validText(it.Text, maxItemTextLength):
		return fmt.Errorf("item %q: text must be 1..%d characters of valid UTF-8 without control characters", it.Code, maxItemTextLength)
	}
	return nil
}

// validText is a non-empty text of at most limit characters, valid UTF-8, with no control character.
func validText(s string, limit int) bool {
	if s == "" || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return false
	}
	return utf8.RuneCountInString(s) <= limit
}

// ID returns the template id.
func (t *Template) ID() shared.TemplateID { return t.def.ID }

// Version returns the version of the template.
func (t *Template) Version() int { return t.def.Version }

// Title returns the title.
func (t *Template) Title() string { return t.def.Title }

// PublishedAt returns the publication instant, in UTC.
func (t *Template) PublishedAt() time.Time { return t.publishedAt }

// Items returns a copy of the items, in the author's order.
func (t *Template) Items() []Item { return slices.Clone(t.def.Items) }

// Item returns the item with the code and whether the template lists it.
func (t *Template) Item(code ItemCode) (Item, bool) {
	for _, it := range t.def.Items {
		if it.Code == code {
			return it, true
		}
	}
	return Item{}, false
}

// SameContent reports whether o has the same title and items as t, in the same order. The publication instant is
// not content.
func (t *Template) SameContent(o *Template) bool {
	return t.def.Title == o.def.Title && slices.Equal(t.def.Items, o.def.Items)
}

// Reconcile compares a template being published (t) with the stored one of the same id and version, nil when
// there is none. It returns created = true when there is none, created = false (a repeat, nothing to store) when
// the content is the same, and ErrTemplateVersionImmutable when it is not. Two templates of another id or version
// are ErrTemplateMismatch: the caller looked up the wrong one.
func (t *Template) Reconcile(existing *Template) (created bool, err error) {
	if existing == nil {
		return true, nil
	}
	if existing.def.ID != t.def.ID || existing.def.Version != t.def.Version {
		return false, ErrTemplateMismatch
	}
	if !t.SameContent(existing) {
		return false, fmt.Errorf("%w: %s version %d", ErrTemplateVersionImmutable, t.def.ID, t.def.Version)
	}
	return false, nil
}
