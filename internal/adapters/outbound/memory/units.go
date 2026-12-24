package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Units returns the ports.UnitRepo view of the store.
func (s *Store) Units() ports.UnitRepo { return units{s} }

type units struct{ s *Store }

// Save inserts when expected is 0 and updates when it is the stored version. A stale version or an id that exists
// is repository.ErrConcurrentUpdate; the natural key of another unit is repository.ErrUnitAlreadyRegistered.
func (r units) Save(ctx context.Context, u *equipment.Unit, expected int64) (err error) {
	snap := u.Snapshot()
	key := unitKey{site: snap.Site, code: snap.Code}
	r.s.locked(ctx, func() {
		cur, exists := r.s.st.units[snap.ID]
		if (expected == 0 && exists) || (expected != 0 && (!exists || cur.Version != expected)) {
			err = repository.ErrConcurrentUpdate
			return
		}
		if owner, taken := r.s.st.unitsByKey[key]; taken && owner != snap.ID {
			err = repository.ErrUnitAlreadyRegistered
			return
		}
		r.s.st.units[snap.ID] = snap
		r.s.st.unitsByKey[key] = snap.ID
	})
	return err
}

func (r units) Get(ctx context.Context, id shared.UnitID) (u *equipment.Unit, err error) {
	r.s.locked(ctx, func() {
		snap, ok := r.s.st.units[id.String()]
		if !ok {
			err = fmt.Errorf("%w: unit %s", ports.ErrNotFound, id)
			return
		}
		u, err = equipment.RestoreUnit(snap)
	})
	return u, err
}

// GetForUpdate is Get: a unit of work holds the whole store for its duration. The lock is noted for LockOrders.
func (r units) GetForUpdate(ctx context.Context, id shared.UnitID) (*equipment.Unit, error) {
	r.s.locked(ctx, func() { r.s.noteLock(ctx, Lock{Rank: RankUnit, Key: id.String(), Kind: "update"}) })
	return r.Get(ctx, id)
}

func (r units) GetByKey(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (u *equipment.Unit, err error) {
	r.s.locked(ctx, func() {
		id, ok := r.s.st.unitsByKey[unitKey{site: site.String(), code: code.String()}]
		if !ok {
			err = fmt.Errorf("%w: unit %s at %s", ports.ErrNotFound, code, site)
			return
		}
		u, err = equipment.RestoreUnit(r.s.st.units[id])
	})
	return u, err
}

// GetByKeyForUpdate is GetByKey, for the same reason.
func (r units) GetByKeyForUpdate(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (*equipment.Unit, error) {
	u, err := r.GetByKey(ctx, site, code)
	if err == nil {
		r.s.locked(ctx, func() { r.s.noteLock(ctx, Lock{Rank: RankUnit, Key: u.ID().String(), Kind: "update"}) })
	}
	return u, err
}

func (r units) List(ctx context.Context, f repository.UnitFilter) ([]*equipment.Unit, error) {
	if f.Limit < 1 || f.Site == "" {
		return nil, repository.ErrInvalidFilter
	}
	var snaps []equipment.UnitSnapshot
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.units {
			if snap.Site == f.Site.String() && (f.TypeCode == "" || snap.TypeCode == f.TypeCode.String()) &&
				(f.Status == "" || snap.Status == string(f.Status)) && (f.After == "" || snap.Code > f.After.String()) {
				snaps = append(snaps, snap)
			}
		}
	})
	slices.SortFunc(snaps, func(a, b equipment.UnitSnapshot) int { return strings.Compare(a.Code, b.Code) })
	if len(snaps) > f.Limit {
		snaps = snaps[:f.Limit]
	}
	out := make([]*equipment.Unit, 0, len(snaps))
	for _, snap := range snaps {
		u, err := equipment.RestoreUnit(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func (r units) AnyOfType(ctx context.Context, code shared.TypeCode) (found bool, err error) {
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.units {
			if snap.TypeCode == code.String() {
				found = true
				return
			}
		}
	})
	return found, nil
}
