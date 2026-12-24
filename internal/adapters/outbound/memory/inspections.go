package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Templates returns the ports.TemplateRepo view of the store.
func (s *Store) Templates() ports.TemplateRepo { return templates{s} }

type templates struct{ s *Store }

// Add inserts the template; a (id, version) that exists is repository.ErrConcurrentUpdate.
func (r templates) Add(ctx context.Context, t *inspection.Template) (err error) {
	snap := t.Snapshot()
	k := templateKey{id: snap.ID, version: snap.Version}
	r.s.locked(ctx, func() {
		if _, exists := r.s.st.templates[k]; exists {
			err = repository.ErrConcurrentUpdate
			return
		}
		r.s.st.templates[k] = snap
	})
	return err
}

func (r templates) Get(ctx context.Context, id shared.TemplateID, version int) (t *inspection.Template, err error) {
	r.s.locked(ctx, func() {
		snap, ok := r.s.st.templates[templateKey{id: id.String(), version: version}]
		if !ok {
			err = fmt.Errorf("%w: template %s version %d", ports.ErrNotFound, id, version)
			return
		}
		t, err = inspection.RestoreTemplate(snap)
	})
	return t, err
}

func (r templates) Latest(ctx context.Context, id shared.TemplateID) (t *inspection.Template, err error) {
	r.s.locked(ctx, func() {
		best, found := inspection.TemplateSnapshot{}, false
		for k, snap := range r.s.st.templates {
			if k.id == id.String() && (!found || snap.Version > best.Version) {
				best, found = snap, true
			}
		}
		if !found {
			err = fmt.Errorf("%w: template %s", ports.ErrNotFound, id)
			return
		}
		t, err = inspection.RestoreTemplate(best)
	})
	return t, err
}

// ListLatest returns the highest version of each template id, by id bytewise, strictly after the cursor.
func (r templates) ListLatest(ctx context.Context, f repository.TemplateFilter) (out []*inspection.Template, err error) {
	if f.Limit < 1 {
		return nil, repository.ErrInvalidFilter
	}
	r.s.locked(ctx, func() {
		latest := map[string]inspection.TemplateSnapshot{}
		for k, snap := range r.s.st.templates {
			if k.id > f.After.String() && snap.Version > latest[k.id].Version {
				latest[k.id] = snap
			}
		}
		ids := make([]string, 0, len(latest))
		for id := range latest {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		if len(ids) > f.Limit {
			ids = ids[:f.Limit]
		}
		for _, id := range ids {
			var t *inspection.Template
			if t, err = inspection.RestoreTemplate(latest[id]); err != nil {
				return
			}
			out = append(out, t)
		}
	})
	return out, err
}

// Inspections returns the ports.InspectionRepo view of the store.
func (s *Store) Inspections() ports.InspectionRepo { return inspections{s} }

type inspections struct{ s *Store }

// Add inserts the inspection; an id that exists is repository.ErrConcurrentUpdate.
func (r inspections) Add(ctx context.Context, i *inspection.PreUseInspection) (err error) {
	snap := i.Snapshot()
	r.s.locked(ctx, func() {
		if _, exists := r.s.st.inspections[snap.ID]; exists {
			err = repository.ErrConcurrentUpdate
			return
		}
		r.s.st.inspections[snap.ID] = snap
	})
	return err
}

func (r inspections) Get(ctx context.Context, id shared.InspectionID) (i *inspection.PreUseInspection, err error) {
	r.s.locked(ctx, func() {
		snap, ok := r.s.st.inspections[id.String()]
		if !ok {
			err = fmt.Errorf("%w: inspection %s", ports.ErrNotFound, id)
			return
		}
		i, err = inspection.RestoreInspection(snap)
	})
	return i, err
}

func (r inspections) ListByUnit(ctx context.Context, f repository.InspectionFilter) ([]*inspection.PreUseInspection, error) {
	if f.Limit < 1 {
		return nil, repository.ErrInvalidFilter
	}
	var snaps []inspection.InspectionSnapshot
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.inspections {
			if snap.UnitID == f.UnitID.String() && afterKey(snap, f.After) {
				snaps = append(snaps, snap)
			}
		}
	})
	slices.SortFunc(snaps, func(a, b inspection.InspectionSnapshot) int {
		if c := b.RecordedAt.Compare(a.RecordedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	if len(snaps) > f.Limit {
		snaps = snaps[:f.Limit]
	}
	out := make([]*inspection.PreUseInspection, 0, len(snaps))
	for _, snap := range snaps {
		i, err := inspection.RestoreInspection(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

// afterKey reports whether the row sorts strictly after the position in the newest-first order.
func afterKey(snap inspection.InspectionSnapshot, after *repository.InspectionAfter) bool {
	if after == nil {
		return true
	}
	if c := snap.RecordedAt.Compare(after.RecordedAt); c != 0 {
		return c < 0
	}
	return snap.ID < after.ID.String()
}
