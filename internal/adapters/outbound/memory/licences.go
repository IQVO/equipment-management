package memory

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Licences returns the ports.LicenceRepo view of the store.
func (s *Store) Licences() ports.LicenceRepo { return licences{s} }

type licences struct{ s *Store }

// Save inserts when expected is 0 and replaces when it is the stored version; anything else is
// repository.ErrConcurrentUpdate.
func (r licences) Save(ctx context.Context, st *licence.Standing, expected int64) (err error) {
	snap := st.Snapshot()
	key := licenceKey{associate: snap.Associate, qualification: snap.Qualification}
	r.s.locked(ctx, func() {
		cur, exists := r.s.st.licences[key]
		if (expected == 0 && exists) || (expected != 0 && (!exists || cur.Version != expected)) {
			err = repository.ErrConcurrentUpdate
			return
		}
		r.s.st.licences[key] = snap
	})
	return err
}

func (r licences) get(ctx context.Context, a shared.AssociateID, q shared.QualificationName, kind string) (st *licence.Standing, err error) {
	r.s.locked(ctx, func() {
		if kind != "" {
			r.s.noteLock(ctx, Lock{Rank: RankLicence, Key: a.String() + "/" + q.String(), Kind: kind})
		}
		snap, ok := r.s.st.licences[licenceKey{associate: a.String(), qualification: q.String()}]
		if !ok {
			err = fmt.Errorf("%w: licence %s of %s", ports.ErrNotFound, q, a)
			return
		}
		st, err = licence.Restore(snap)
	})
	return st, err
}

func (r licences) Get(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	return r.get(ctx, a, q, "")
}

// GetForShare is Get: a unit of work holds the whole store for its duration. The lock is noted for LockOrders.
func (r licences) GetForShare(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	return r.get(ctx, a, q, "share")
}

// GetForUpdate is Get, for the same reason.
func (r licences) GetForUpdate(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	return r.get(ctx, a, q, "update")
}

// Feed returns the ports.LicenceFeed view of the store.
func (s *Store) Feed() ports.LicenceFeed { return feed{s} }

type feed struct{ s *Store }

func (r feed) LastAppliedAt(ctx context.Context) (at time.Time, ok bool, err error) {
	r.s.locked(ctx, func() { at, ok = r.s.st.feedAt, !r.s.st.feedAt.IsZero() })
	return at, ok, nil
}

// RecordApplied moves the record forward only.
func (r feed) RecordApplied(ctx context.Context, at time.Time) error {
	r.s.locked(ctx, func() {
		if at.After(r.s.st.feedAt) {
			r.s.st.feedAt = at.UTC()
		}
	})
	return nil
}

// Processed returns the ports.ProcessedEvents view of the store.
func (s *Store) Processed() ports.ProcessedEvents { return processed{s} }

type processed struct{ s *Store }

// Claim records the event id and reports whether it was new. The claim is part of the unit of work it was made in.
func (r processed) Claim(ctx context.Context, id string, at time.Time) (first bool, err error) {
	r.s.locked(ctx, func() {
		if _, seen := r.s.st.processed[id]; !seen {
			r.s.st.processed[id] = at
			first = true
		}
	})
	return first, nil
}
