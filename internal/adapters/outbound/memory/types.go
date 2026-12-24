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

// Types returns the ports.TypeRepo view of the store.
func (s *Store) Types() ports.TypeRepo { return types{s} }

type types struct{ s *Store }

// Save inserts when expected is 0 and updates when it is the stored version; anything else is
// repository.ErrConcurrentUpdate.
func (r types) Save(ctx context.Context, t *equipment.Type, expected int64) (err error) {
	snap := t.Snapshot()
	r.s.locked(ctx, func() {
		cur, exists := r.s.st.types[snap.Code]
		if (expected == 0 && exists) || (expected != 0 && (!exists || cur.Version != expected)) {
			err = repository.ErrConcurrentUpdate
			return
		}
		r.s.st.types[snap.Code] = snap
	})
	return err
}

func (r types) Get(ctx context.Context, code shared.TypeCode) (t *equipment.Type, err error) {
	r.s.locked(ctx, func() {
		snap, ok := r.s.st.types[code.String()]
		if !ok {
			err = fmt.Errorf("%w: type %s", ports.ErrNotFound, code)
			return
		}
		t, err = equipment.RestoreType(snap)
	})
	return t, err
}

// GetForUpdate is Get: a unit of work holds the whole store for its duration. The lock is noted for LockOrders.
func (r types) GetForUpdate(ctx context.Context, code shared.TypeCode) (*equipment.Type, error) {
	r.s.locked(ctx, func() { r.s.noteLock(ctx, Lock{Rank: RankType, Key: code.String(), Kind: "update"}) })
	return r.Get(ctx, code)
}

// GetForShare is Get, for the same reason.
func (r types) GetForShare(ctx context.Context, code shared.TypeCode) (*equipment.Type, error) {
	r.s.locked(ctx, func() { r.s.noteLock(ctx, Lock{Rank: RankType, Key: code.String(), Kind: "share"}) })
	return r.Get(ctx, code)
}

func (r types) List(ctx context.Context, f repository.TypeFilter) ([]*equipment.Type, error) {
	if f.Limit < 1 {
		return nil, repository.ErrInvalidFilter
	}
	var snaps []equipment.TypeSnapshot
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.types {
			if (f.Class == "" || snap.Class == string(f.Class)) && (f.After == "" || snap.Code > f.After.String()) {
				snaps = append(snaps, snap)
			}
		}
	})
	slices.SortFunc(snaps, func(a, b equipment.TypeSnapshot) int { return strings.Compare(a.Code, b.Code) })
	if len(snaps) > f.Limit {
		snaps = snaps[:f.Limit]
	}
	out := make([]*equipment.Type, 0, len(snaps))
	for _, snap := range snaps {
		t, err := equipment.RestoreType(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
