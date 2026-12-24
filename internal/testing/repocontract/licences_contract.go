package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// RunLicenceRepoContract runs the contract of ports.LicenceRepo and ports.LicenceFeed.
func RunLicenceRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"licences-miss-is-not-found": licenceMiss, "licences-round-trip": licenceRoundTrip, "licences-keys-are-independent": licenceKeys,
		"licences-version-guard": licenceVersionGuard, "licences-locking-reads-are-reads": licenceLockingReads,
		"licences-concurrent-same-key": licenceRaceInsert, "licences-concurrent-locked-updates": licenceRaceLocked,
		"licences-concurrent-stale-updates": licenceRaceStale, "licence-feed-never-applied": feedNever, "licence-feed-moves-forward-only": feedForward,
		"licence-feed-rolls-back-with-its-unit-of-work": feedRollback,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

const reach = shared.QualificationName("reach-truck")

func grant(t *testing.T, who shared.AssociateID, q shared.QualificationName, version int64, from time.Time, until time.Time) *licence.Standing {
	t.Helper()
	s, _, err := licence.Apply(nil, licence.Granted{Associate: who, Qualification: q, ValidFrom: from, ValidUntil: until, Version: shared.Version(version)})
	must(t, err)
	return &s
}

func revoke(t *testing.T, who shared.AssociateID, q shared.QualificationName, version int64) *licence.Standing {
	t.Helper()
	s, _, err := licence.Apply(nil, licence.Revoked{Associate: who, Qualification: q, At: created, Version: shared.Version(version)})
	must(t, err)
	return &s
}

func sameStanding(a, b licence.StandingSnapshot) bool {
	same := func(x, y *time.Time) bool { return (x == nil) == (y == nil) && (x == nil || x.Equal(*y)) }
	if !a.ValidFrom.Equal(b.ValidFrom) || !same(a.ValidUntil, b.ValidUntil) || !same(a.RevokedAt, b.RevokedAt) {
		return false
	}
	a.ValidFrom, b.ValidFrom, a.ValidUntil, b.ValidUntil, a.RevokedAt, b.RevokedAt = time.Time{}, time.Time{}, nil, nil, nil, nil
	return reflect.DeepEqual(a, b)
}

func licenceMiss(t *testing.T, e Env) {
	ctx := context.Background()
	_, err := e.Licences.Get(ctx, "A-1", reach)
	notFound(t, "Get", err)
	_, err = e.Licences.GetForShare(ctx, "A-1", reach)
	notFound(t, "GetForShare", err)
	_, err = e.Licences.GetForUpdate(ctx, "A-1", reach)
	notFound(t, "GetForUpdate", err)
}

// A standing comes back as it was saved: with an end and without, and revoked (a revoked row holds no window).
func licenceRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	zone := time.FixedZone("UTC+2", 2*60*60)
	for i, st := range []*licence.Standing{
		grant(t, "A-1", reach, 3, created.In(zone), time.Time{}),
		grant(t, "A-2", reach, 1, created, created.Add(48*time.Hour).In(zone)),
		revoke(t, "A-3", reach, 5),
	} {
		must(t, e.Licences.Save(ctx, st, 0))
		got, err := e.Licences.Get(ctx, st.Associate(), st.Qualification())
		if err != nil || !sameStanding(got.Snapshot(), st.Snapshot()) {
			t.Fatalf("standing %d: Get = %+v, %v; want %+v", i, got, err, st.Snapshot())
		}
	}
}

// A key is the associate and the qualification together: the other qualification of the associate and the other
// associate of the qualification are different rows.
func licenceKeys(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Licences.Save(ctx, grant(t, "A-1", reach, 1, created, time.Time{}), 0))
	must(t, e.Licences.Save(ctx, revoke(t, "A-1", "forklift", 1), 0))
	must(t, e.Licences.Save(ctx, grant(t, "A-2", reach, 1, created, time.Time{}), 0))
	for _, c := range []struct {
		who     shared.AssociateID
		q       shared.QualificationName
		revoked bool
	}{{"A-1", reach, false}, {"A-1", "forklift", true}, {"A-2", reach, false}} {
		got, err := e.Licences.Get(ctx, c.who, c.q)
		if err != nil || got.Revoked() != c.revoked || got.Associate() != c.who || got.Qualification() != c.q {
			t.Fatalf("Get(%s, %s) = %+v, %v", c.who, c.q, got, err)
		}
	}
	_, err := e.Licences.Get(ctx, "A-2", "forklift")
	notFound(t, "Get of a key never saved", err)
}

func licenceVersionGuard(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Licences.Save(ctx, grant(t, "A-1", reach, 3, created, time.Time{}), 0))
	if err := e.Licences.Save(ctx, grant(t, "A-1", reach, 4, created, time.Time{}), 0); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an insert over a stored key = %v, want ErrConcurrentUpdate", err)
	}
	if err := e.Licences.Save(ctx, revoke(t, "A-1", reach, 4), 2); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("a stale version = %v, want ErrConcurrentUpdate", err)
	}
	if err := e.Licences.Save(ctx, revoke(t, "A-2", reach, 4), 3); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("an update of a key with no row = %v, want ErrConcurrentUpdate", err)
	}
	must(t, e.Licences.Save(ctx, revoke(t, "A-1", reach, 4), 3))
	if got, _ := e.Licences.Get(ctx, "A-1", reach); got.Version() != 4 || !got.Revoked() {
		t.Fatalf("the update is not stored: %+v", got.Snapshot())
	}
	if err := e.Licences.Save(ctx, grant(t, "A-1", reach, 5, created, time.Time{}), 3); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("the same expectation twice = %v, want ErrConcurrentUpdate", err)
	}
}

func licenceLockingReads(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Licences.Save(ctx, grant(t, "A-1", reach, 1, created, time.Time{}), 0))
	must(t, e.UoW.Do(ctx, func(ctx context.Context) error {
		for name, get := range map[string]func(context.Context, shared.AssociateID, shared.QualificationName) (*licence.Standing, error){
			"GetForShare": e.Licences.GetForShare, "GetForUpdate": e.Licences.GetForUpdate,
		} {
			if got, err := get(ctx, "A-1", reach); err != nil || got.Version() != 1 {
				t.Errorf("%s = %v, %v", name, got, err)
			}
		}
		return nil
	}))
}

// Writers racing to give one key its first row: one wins, the rest get ErrConcurrentUpdate.
func licenceRaceInsert(t *testing.T, e Env) {
	ctx := context.Background()
	errs := race(writers, func(i int) error {
		st := grant(t, "A-1", reach, int64(i+1), created, time.Time{})
		return e.UoW.Do(ctx, func(ctx context.Context) error { return e.Licences.Save(ctx, st, 0) })
	})
	if won := countWinners(t, errs, repository.ErrConcurrentUpdate); won != 1 {
		t.Fatalf("%d writers won, want exactly 1", won)
	}
}

// Writers that read the row for update inside a unit of work are serialised: none is refused, each sees the version
// the one before it saved.
func licenceRaceLocked(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Licences.Save(ctx, grant(t, "A-1", reach, 1, created, time.Time{}), 0))
	errs := race(writers, func(int) error {
		return e.UoW.Do(ctx, func(ctx context.Context) error {
			cur, err := e.Licences.GetForUpdate(ctx, "A-1", reach)
			if err != nil {
				return err
			}
			next, _, err := licence.Apply(cur, licence.Revoked{Associate: "A-1", Qualification: reach, At: created, Version: cur.Version() + 1})
			if err != nil {
				return err
			}
			return e.Licences.Save(ctx, &next, int64(cur.Version()))
		})
	})
	for _, err := range errs {
		if err != nil {
			t.Fatalf("a locked update was refused: %v", err)
		}
	}
	if got, err := e.Licences.Get(ctx, "A-1", reach); err != nil || got.Version() != 1+writers {
		t.Fatalf("final standing = %+v, %v; want version %d", got, err, 1+writers)
	}
}

// Writers that all loaded version 1 and then save: one wins, the others get ErrConcurrentUpdate.
func licenceRaceStale(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Licences.Save(ctx, grant(t, "A-1", reach, 1, created, time.Time{}), 0))
	errs := race(writers, func(i int) error {
		return e.Licences.Save(ctx, revoke(t, "A-1", reach, int64(i+2)), 1)
	})
	if won := countWinners(t, errs, repository.ErrConcurrentUpdate); won != 1 {
		t.Fatalf("%d writers won, want exactly 1", won)
	}
}

func feedNever(t *testing.T, e Env) {
	if at, ok, err := e.Feed.LastAppliedAt(context.Background()); err != nil || ok || !at.IsZero() {
		t.Fatalf("LastAppliedAt of a feed that never delivered = %v, %v, %v", at, ok, err)
	}
}

// The record moves forward only: an earlier instant leaves the stored one, and an instant is an instant in any zone.
func feedForward(t *testing.T, e Env) {
	ctx := context.Background()
	zone := time.FixedZone("UTC-3", -3*60*60)
	must(t, e.Feed.RecordApplied(ctx, created.In(zone)))
	if at, ok, err := e.Feed.LastAppliedAt(ctx); err != nil || !ok || !at.Equal(created) {
		t.Fatalf("LastAppliedAt = %v, %v, %v; want %v", at, ok, err, created)
	}
	must(t, e.Feed.RecordApplied(ctx, created.Add(-time.Hour)))
	if at, _, _ := e.Feed.LastAppliedAt(ctx); !at.Equal(created) {
		t.Fatalf("an earlier instant moved the record back to %v", at)
	}
	must(t, e.Feed.RecordApplied(ctx, created.Add(time.Hour)))
	if at, _, _ := e.Feed.LastAppliedAt(ctx); !at.Equal(created.Add(time.Hour)) {
		t.Fatalf("a later instant did not move the record: %v", at)
	}
}

// The record commits or rolls back with the unit of work it was written in, so the licence it came with and the
// guard it lifts never disagree.
func feedRollback(t *testing.T, e Env) {
	ctx := context.Background()
	boom := errors.New("boom")
	err := e.UoW.Do(ctx, func(ctx context.Context) error {
		must(t, e.Licences.Save(ctx, grant(t, "A-1", reach, 1, created, time.Time{}), 0))
		must(t, e.Feed.RecordApplied(ctx, created))
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Do = %v", err)
	}
	if _, ok, _ := e.Feed.LastAppliedAt(ctx); ok {
		t.Fatal("a rolled-back unit of work recorded the feed")
	}
	// An earlier commit survives a later rollback, whatever the later one wrote.
	must(t, e.Feed.RecordApplied(ctx, created))
	_ = e.UoW.Do(ctx, func(ctx context.Context) error {
		must(t, e.Feed.RecordApplied(ctx, created.Add(time.Hour)))
		return boom
	})
	if at, ok, _ := e.Feed.LastAppliedAt(ctx); !ok || !at.Equal(created) {
		t.Fatalf("after a rollback the record is %v, %v; want the earlier commit %v", at, ok, created)
	}
	_, err = e.Licences.Get(ctx, "A-1", reach)
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("a rolled-back unit of work kept the standing: %v", err)
	}
}
