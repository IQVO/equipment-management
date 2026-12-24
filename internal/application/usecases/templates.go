package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// PublishTemplate publishes a version of a checklist. The same content under a published version is a repeat: it
// stores nothing and answers the stored version with Created false. Other content under it is
// inspection.ErrTemplateVersionImmutable, and a version above 1 whose predecessor is not published is
// inspection.ErrTemplateVersionGap. Publishing raises no event: nothing outside this context reads a checklist.
func (s *Service) PublishTemplate(ctx context.Context, in TemplateInput) (views.PublishedView, error) {
	var out views.PublishedView
	err := s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		id := shared.TemplateID(in.ID)
		var existing *inspection.Template
		previous := false
		if id.Valid() && in.Version >= 1 {
			var err error
			if existing, err = s.template(ctx, id, in.Version); err != nil {
				return err
			}
			if in.Version > 1 {
				p, err := s.template(ctx, id, in.Version-1)
				if err != nil {
					return err
				}
				previous = p != nil
			}
		}
		t, err := inspection.Publish(now, in.definition(), previous)
		if err != nil {
			return err
		}
		created, err := t.Reconcile(existing)
		if err != nil {
			return err
		}
		if !created {
			out = views.PublishedView{Template: toTemplateView(existing)}
			return nil
		}
		out = views.PublishedView{Template: toTemplateView(t), Created: true}
		return s.d.Templates.Add(ctx, t)
	})
	if err != nil {
		return views.PublishedView{}, err
	}
	return out, nil
}

// template returns the version of the template, or nil when it is not published.
func (s *Service) template(ctx context.Context, id shared.TemplateID, version int) (*inspection.Template, error) {
	t, err := s.d.Templates.Get(ctx, id, version)
	if errors.Is(err, ports.ErrNotFound) {
		return nil, nil
	}
	return t, err
}

// GetTemplate returns a published version of a checklist.
func (s *Service) GetTemplate(ctx context.Context, id string, version int) (views.TemplateView, error) {
	tid, err := shared.NewTemplateID(id)
	if err != nil {
		return views.TemplateView{}, err
	}
	t, err := s.d.Templates.Get(ctx, tid, version)
	if err != nil {
		return views.TemplateView{}, notFound(err, "checklist "+tid.String())
	}
	return toTemplateView(t), nil
}

// GetLatestTemplate returns the highest published version of a checklist.
func (s *Service) GetLatestTemplate(ctx context.Context, id string) (views.TemplateView, error) {
	tid, err := shared.NewTemplateID(id)
	if err != nil {
		return views.TemplateView{}, err
	}
	t, err := s.d.Templates.Latest(ctx, tid)
	if err != nil {
		return views.TemplateView{}, notFound(err, "checklist "+tid.String())
	}
	return toTemplateView(t), nil
}

// ListTemplates returns a page of the checklists ordered by template id, one summary of the latest published version
// of each.
func (s *Service) ListTemplates(ctx context.Context, q ListTemplatesQuery) (views.Page[views.TemplateSummaryView], error) {
	none := views.Page[views.TemplateSummaryView]{}
	limit, fetch, err := pageSize(q.Limit)
	if err != nil {
		return none, err
	}
	after, err := templateCursor(q.Cursor)
	if err != nil {
		return none, err
	}
	rows, err := s.d.Templates.ListLatest(ctx, repository.TemplateFilter{Limit: fetch, After: after})
	if err != nil {
		return none, err
	}
	page, more := paging.Trim(rows, limit)
	out := views.Page[views.TemplateSummaryView]{Items: make([]views.TemplateSummaryView, 0, len(page))}
	for _, t := range page {
		out.Items = append(out.Items, views.TemplateSummaryView{
			ID: t.ID().String(), LatestVersion: t.Version(), Title: t.Title(), ItemCount: len(t.Items()), PublishedAt: t.PublishedAt(),
		})
	}
	if more {
		out.NextCursor = paging.Encode(page[len(page)-1].ID().String())
	}
	return out, nil
}
