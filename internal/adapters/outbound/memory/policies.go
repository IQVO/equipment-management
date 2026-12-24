package memory

import (
	"context"
	"fmt"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Policies returns the ports.PolicyRepo view of the store.
func (s *Store) Policies() ports.PolicyRepo { return policies{s} }

type policies struct{ s *Store }

// Save inserts when expected is 0 and updates when it is the stored version; anything else is
// repository.ErrConcurrentUpdate.
func (r policies) Save(ctx context.Context, p *policy.Policy, expected int64) (err error) {
	snap := p.Snapshot()
	r.s.locked(ctx, func() {
		cur, exists := r.s.st.policies[snap.Site]
		if (expected == 0 && exists) || (expected != 0 && (!exists || cur.Version != expected)) {
			err = repository.ErrConcurrentUpdate
			return
		}
		r.s.st.policies[snap.Site] = snap
	})
	return err
}

func (r policies) Get(ctx context.Context, site shared.SiteCode) (p *policy.Policy, err error) {
	r.s.locked(ctx, func() {
		snap, ok := r.s.st.policies[site.String()]
		if !ok {
			err = fmt.Errorf("%w: policy of %s", ports.ErrNotFound, site)
			return
		}
		p, err = policy.Restore(snap)
	})
	return p, err
}
