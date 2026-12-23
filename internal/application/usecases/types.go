package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// DefineType defines a new type. A code that has a type already is ErrTypeAlreadyDefined, and a pinned checklist
// version that is not published is ErrUnknownTemplate; the domain's own refusals (an invalid definition) come
// through unchanged. It raises TypeDefined.
func (s *Service) DefineType(ctx context.Context, in TypeInput) (views.TypeView, error) {
	var out views.TypeView
	err := s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		t, err := equipment.DefineType(now, in.definition())
		if err != nil {
			return err
		}
		if _, err := s.d.Types.GetForUpdate(ctx, t.Code()); err == nil {
			return fmt.Errorf("%w: %s", ErrTypeAlreadyDefined, t.Code())
		} else if !errors.Is(err, ports.ErrNotFound) {
			return err
		}
		if err := s.requireTemplate(ctx, t.Checklist()); err != nil {
			return err
		}
		out = toTypeView(t)
		return s.saveType(ctx, t, 0)
	})
	if err != nil {
		return views.TypeView{}, err
	}
	return out, nil
}

// RedefineType replaces the definition of a type, given the version the caller read: another stored version is
// repository.ErrConcurrentUpdate. A class change while the type has units is equipment.ErrTypeHasUnits, a definition
// equal to the current one is equipment.ErrNoChange. It raises TypeDefined.
func (s *Service) RedefineType(ctx context.Context, in TypeInput, version int64) (views.TypeView, error) {
	code, err := shared.NewTypeCode(in.Code)
	if err != nil {
		return views.TypeView{}, err
	}
	var out views.TypeView
	err = s.inUnit(ctx, func(ctx context.Context, now time.Time) error {
		t, err := s.d.Types.GetForUpdate(ctx, code)
		if err != nil {
			return notFound(err, "type "+code.String())
		}
		loaded := int64(t.Version())
		if loaded != version {
			return fmt.Errorf("%w: type %s is at version %d, not %d", repository.ErrConcurrentUpdate, code, loaded, version)
		}
		hasUnits, err := s.d.Units.AnyOfType(ctx, code)
		if err != nil {
			return err
		}
		if err := t.Redefine(now, in.definition(), hasUnits); err != nil {
			return err
		}
		if err := s.requireTemplate(ctx, t.Checklist()); err != nil {
			return err
		}
		out = toTypeView(t)
		return s.saveType(ctx, t, loaded)
	})
	if err != nil {
		return views.TypeView{}, err
	}
	return out, nil
}

// saveType saves the type guarded by the version loaded (0 for a new type) and appends the events it raised, both
// inside the caller's unit of work.
func (s *Service) saveType(ctx context.Context, t *equipment.Type, loaded int64) error {
	if err := s.d.Types.Save(ctx, t, loaded); err != nil {
		return err
	}
	return s.d.Events.Append(ctx, eventsOf(t.PullEvents())...)
}

// requireTemplate refuses a pinned checklist version that is not published. No pin is fine.
func (s *Service) requireTemplate(ctx context.Context, c equipment.Checklist) error {
	if c.IsZero() {
		return nil
	}
	if _, err := s.d.Templates.Get(ctx, c.TemplateID, c.Version); err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return fmt.Errorf("%w: %s version %d", ErrUnknownTemplate, c.TemplateID, c.Version)
		}
		return err
	}
	return nil
}

// GetType returns the type with the code.
func (s *Service) GetType(ctx context.Context, code string) (views.TypeView, error) {
	c, err := shared.NewTypeCode(code)
	if err != nil {
		return views.TypeView{}, err
	}
	t, err := s.d.Types.Get(ctx, c)
	if err != nil {
		return views.TypeView{}, notFound(err, "type "+c.String())
	}
	return toTypeView(t), nil
}

// ListTypes returns a page of the types ordered by code, optionally of one class.
func (s *Service) ListTypes(ctx context.Context, q ListTypesQuery) (views.Page[views.TypeView], error) {
	class, err := classFilter(q.Class)
	if err != nil {
		return views.Page[views.TypeView]{}, err
	}
	limit, fetch, err := pageSize(q.Limit)
	if err != nil {
		return views.Page[views.TypeView]{}, err
	}
	after, err := typeCursor(q.Cursor)
	if err != nil {
		return views.Page[views.TypeView]{}, err
	}
	rows, err := s.d.Types.List(ctx, repository.TypeFilter{Class: class, Limit: fetch, After: after})
	if err != nil {
		return views.Page[views.TypeView]{}, err
	}
	page, more := paging.Trim(rows, limit)
	out := views.Page[views.TypeView]{Items: make([]views.TypeView, 0, len(page))}
	for _, t := range page {
		out.Items = append(out.Items, toTypeView(t))
	}
	if more {
		out.NextCursor = paging.Encode(page[len(page)-1].Code().String())
	}
	return out, nil
}
