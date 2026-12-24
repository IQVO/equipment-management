package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Sessions returns the ports.SessionRepo view of the store.
func (s *Store) Sessions() ports.SessionRepo { return sessions{s} }

type sessions struct{ s *Store }

// Save inserts when expected is 0 and updates when it is the stored version. A stale version or an id that exists is
// repository.ErrConcurrentUpdate; an ACTIVE session for a unit or an associate that has one is
// repository.ErrUnitHasActiveSession or repository.ErrAssociateHasActiveSession, the unit's first.
func (r sessions) Save(ctx context.Context, sess *session.Session, expected int64) (err error) {
	snap := sess.Snapshot()
	r.s.locked(ctx, func() {
		cur, exists := r.s.st.sessions[snap.ID]
		if (expected == 0 && exists) || (expected != 0 && (!exists || cur.Version != expected)) {
			err = repository.ErrConcurrentUpdate
			return
		}
		if err = r.s.st.activeConflict(snap); err != nil {
			return
		}
		r.s.st.sessions[snap.ID] = snap
	})
	return err
}

// activeConflict reports the active-session rule the snapshot would break: no two ACTIVE sessions on one unit, none
// for one associate.
func (st state) activeConflict(snap session.Snapshot) error {
	if snap.Status != string(session.StatusActive) {
		return nil
	}
	var byAssociate bool
	for id, other := range st.sessions {
		if id == snap.ID || other.Status != string(session.StatusActive) {
			continue
		}
		if other.UnitID == snap.UnitID {
			return repository.ErrUnitHasActiveSession
		}
		byAssociate = byAssociate || other.AssociateID == snap.AssociateID
	}
	if byAssociate {
		return repository.ErrAssociateHasActiveSession
	}
	return nil
}

func (r sessions) get(ctx context.Context, pick func(state) (session.Snapshot, bool), what string, forUpdate bool) (sess *session.Session, err error) {
	r.s.locked(ctx, func() {
		snap, ok := pick(r.s.st)
		if !ok {
			err = fmt.Errorf("%w: %s", ports.ErrNotFound, what)
			return
		}
		if forUpdate {
			r.s.noteLock(ctx, Lock{Rank: RankSession, Key: snap.ID, Kind: "update"})
		}
		sess, err = session.Restore(snap)
	})
	return sess, err
}

func byID(id shared.SessionID) func(state) (session.Snapshot, bool) {
	return func(st state) (session.Snapshot, bool) { snap, ok := st.sessions[id.String()]; return snap, ok }
}

func activeWhere(match func(session.Snapshot) bool) func(state) (session.Snapshot, bool) {
	return func(st state) (session.Snapshot, bool) {
		for _, snap := range st.sessions {
			if snap.Status == string(session.StatusActive) && match(snap) {
				return snap, true
			}
		}
		return session.Snapshot{}, false
	}
}

func (r sessions) Get(ctx context.Context, id shared.SessionID) (*session.Session, error) {
	return r.get(ctx, byID(id), "session "+id.String(), false)
}

// GetForUpdate is Get: a unit of work holds the whole store for its duration. The lock is noted for LockOrders.
func (r sessions) GetForUpdate(ctx context.Context, id shared.SessionID) (*session.Session, error) {
	return r.get(ctx, byID(id), "session "+id.String(), true)
}

func (r sessions) ActiveByUnit(ctx context.Context, unit shared.UnitID) (*session.Session, error) {
	return r.get(ctx, activeWhere(func(s session.Snapshot) bool { return s.UnitID == unit.String() }), "active session of unit "+unit.String(), false)
}

// ActiveByUnitForUpdate is ActiveByUnit, for the same reason.
func (r sessions) ActiveByUnitForUpdate(ctx context.Context, unit shared.UnitID) (*session.Session, error) {
	return r.get(ctx, activeWhere(func(s session.Snapshot) bool { return s.UnitID == unit.String() }), "active session of unit "+unit.String(), true)
}

func (r sessions) ActiveByAssociate(ctx context.Context, a shared.AssociateID) (*session.Session, error) {
	return r.get(ctx, activeWhere(func(s session.Snapshot) bool { return s.AssociateID == a.String() }), "active session of associate "+a.String(), false)
}

// List returns the sessions newest first (start descending, then id descending), strictly after the position.
func (r sessions) List(ctx context.Context, f repository.SessionFilter) ([]*session.Session, error) {
	if f.Limit < 1 || f.Site == "" {
		return nil, repository.ErrInvalidFilter
	}
	var snaps []session.Snapshot
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.sessions {
			if matches(snap, f) {
				snaps = append(snaps, snap)
			}
		}
	})
	slices.SortFunc(snaps, func(a, b session.Snapshot) int {
		if c := b.StartedAt.Compare(a.StartedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return restoreAll(snaps, f.Limit)
}

func matches(snap session.Snapshot, f repository.SessionFilter) bool {
	if snap.Site != f.Site.String() || (f.Status != "" && snap.Status != string(f.Status)) ||
		(f.Associate != "" && snap.AssociateID != f.Associate.String()) || (f.UnitID != "" && snap.UnitID != f.UnitID.String()) {
		return false
	}
	if f.After == nil {
		return true
	}
	if c := snap.StartedAt.Compare(f.After.StartedAt); c != 0 {
		return c < 0
	}
	return snap.ID < f.After.ID.String()
}

// ListActive returns the ACTIVE sessions of the site that started at or before the bound, oldest first.
func (r sessions) ListActive(ctx context.Context, f repository.ActiveFilter) ([]*session.Session, error) {
	if f.Limit < 1 || f.Site == "" {
		return nil, repository.ErrInvalidFilter
	}
	var snaps []session.Snapshot
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.sessions {
			if snap.Site == f.Site.String() && snap.Status == string(session.StatusActive) && !snap.StartedAt.After(f.StartedAtOrBefore) {
				snaps = append(snaps, snap)
			}
		}
	})
	slices.SortFunc(snaps, func(a, b session.Snapshot) int {
		if c := a.StartedAt.Compare(b.StartedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return restoreAll(snaps, f.Limit)
}

func restoreAll(snaps []session.Snapshot, limit int) ([]*session.Session, error) {
	if len(snaps) > limit {
		snaps = snaps[:limit]
	}
	out := make([]*session.Session, 0, len(snaps))
	for _, snap := range snaps {
		sess, err := session.Restore(snap)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, nil
}

// CountActive returns how many sessions are ACTIVE.
func (r sessions) CountActive(ctx context.Context) (n int, _ error) {
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.sessions {
			if snap.Status == string(session.StatusActive) {
				n++
			}
		}
	})
	return n, nil
}

// ActiveSites returns the sites with an ACTIVE session, once each, in bytewise order.
func (r sessions) ActiveSites(ctx context.Context) ([]shared.SiteCode, error) {
	seen := map[string]bool{}
	r.s.locked(ctx, func() {
		for _, snap := range r.s.st.sessions {
			if snap.Status == string(session.StatusActive) {
				seen[snap.Site] = true
			}
		}
	})
	out := make([]shared.SiteCode, 0, len(seen))
	for site := range seen {
		out = append(out, shared.SiteCode(site))
	}
	slices.Sort(out)
	return out, nil
}
