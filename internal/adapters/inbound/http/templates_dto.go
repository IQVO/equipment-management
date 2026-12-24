package http

import (
	"time"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// itemRequest is one item of a checklist as an author writes it: the wording is the author's, never an operator's.
type itemRequest struct {
	ItemCode           string `json:"item_code"`
	Text               string `json:"text"`
	Required           bool   `json:"required"`
	AllowNotApplicable bool   `json:"allow_not_applicable"`
}

// publishTemplateRequest is the body of PUT /equipment-checklist-templates/{template_id}/versions/{version}: the
// content of the version; its id and its number are the path's.
type publishTemplateRequest struct {
	Title string        `json:"title"`
	Items []itemRequest `json:"items"`
}

func (r publishTemplateRequest) input(id string, version int) usecases.TemplateInput {
	items := make([]usecases.ItemInput, len(r.Items))
	for i, it := range r.Items {
		items[i] = usecases.ItemInput{Code: it.ItemCode, Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	return usecases.TemplateInput{ID: id, Version: version, Title: r.Title, Items: items}
}

// itemBody is one item of a published checklist.
type itemBody struct {
	ItemCode           string `json:"item_code"`
	Text               string `json:"text"`
	Required           bool   `json:"required"`
	AllowNotApplicable bool   `json:"allow_not_applicable"`
}

// templateBody is one published version of a checklist, its items in the author's order.
type templateBody struct {
	TemplateID  string     `json:"template_id"`
	Version     int        `json:"version"`
	Title       string     `json:"title"`
	Items       []itemBody `json:"items"`
	PublishedAt time.Time  `json:"published_at"`
}

func toTemplateBody(v views.TemplateView) templateBody {
	items := make([]itemBody, len(v.Items))
	for i, it := range v.Items {
		items[i] = itemBody{ItemCode: it.Code, Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	return templateBody{TemplateID: v.ID, Version: v.Version, Title: v.Title, Items: items, PublishedAt: v.PublishedAt}
}

// templateSummaryBody is a checklist in a list: its latest version, without the items.
type templateSummaryBody struct {
	TemplateID    string    `json:"template_id"`
	LatestVersion int       `json:"latest_version"`
	Title         string    `json:"title"`
	ItemCount     int       `json:"item_count"`
	PublishedAt   time.Time `json:"published_at"`
}

// templateListBody is a page of checklists.
type templateListBody struct {
	Items      []templateSummaryBody `json:"items"`
	NextCursor string                `json:"nextCursor,omitempty"`
}
