package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// RunSessionListContract runs the contract of the three listings of ports.SessionRepo: the newest-first list with
// its keyset and filters, the oldest-first list of active sessions a sweep reads, and the sites that have any.
func RunSessionListContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"sessions-list-newest-first": sessionListOrder, "sessions-list-pages-without-gaps": sessionListPaging, "sessions-list-filters": sessionListFilters,
		"sessions-list-invalid-filters": sessionListInvalid, "sessions-list-active-oldest-first": sessionListActive,
		"sessions-list-active-invalid-filters": sessionListActiveInvalid, "sessions-active-sites": sessionActiveSites,
		"sessions-count-active": sessionCountActive,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func sessionIDs(ss []*session.Session) []shared.SessionID {
	out := make([]shared.SessionID, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.ID())
	}
	return out
}

// sids names the sessions of the suite by their number.
func sids(ns ...int) []shared.SessionID {
	out := make([]shared.SessionID, 0, len(ns))
	for _, n := range ns {
		out = append(out, sessionID(n))
	}
	return out
}

// seedHistory saves five sessions of one site: 1 and 2 start together (the id breaks the tie), 3 later, 4 later still
// and ended, 5 the latest.
func seedHistory(t *testing.T, e Env) {
	t.Helper()
	ctx := context.Background()
	for _, c := range []struct {
		n    int
		who  string
		min  int
		done bool
	}{{1, "A-1", 0, true}, {2, "A-2", 0, false}, {3, "A-3", 10, false}, {4, "A-4", 20, true}, {5, "A-5", 30, false}} {
		s := signedOn(t, c.n, c.n, c.who, created.Add(time.Duration(c.min)*time.Minute))
		if c.done {
			ended(t, s, created.Add(time.Duration(c.min+5)*time.Minute), session.ReasonOperator)
		}
		must(t, e.Sessions.Save(ctx, s, 0))
	}
}

// Sessions list newest first by start, the id (descending) breaking a tie.
func sessionListOrder(t *testing.T, e Env) {
	seedHistory(t, e)
	ctx := context.Background()
	got, err := e.Sessions.List(ctx, repository.SessionFilter{Site: site, Limit: 100})
	if want := sids(5, 4, 3, 2, 1); err != nil || !reflect.DeepEqual(sessionIDs(got), want) {
		t.Fatalf("List = %v, %v; want %v", sessionIDs(got), err, want)
	}
	// One row a page walks the whole list, across the two sessions that started together.
	var walked []shared.SessionID
	var after *repository.SessionAfter
	for range 5 {
		page, err := e.Sessions.List(ctx, repository.SessionFilter{Site: site, Limit: 1, After: after})
		if err != nil || len(page) != 1 {
			t.Fatalf("a page of one = %v, %v", sessionIDs(page), err)
		}
		walked, after = append(walked, page[0].ID()), &repository.SessionAfter{StartedAt: page[0].StartedAt(), ID: page[0].ID()}
	}
	if want := sids(5, 4, 3, 2, 1); !reflect.DeepEqual(walked, want) {
		t.Fatalf("walking one row at a time = %v, want %v", walked, want)
	}
}

// A list pages without a duplicate or a skip, even when sessions are added between two pages: one that sorts
// behind the cursor is not seen, one ahead of it is.
func sessionListPaging(t *testing.T, e Env) {
	ctx := context.Background()
	seedHistory(t, e)
	page := func(limit int, after *repository.SessionAfter) []*session.Session {
		got, err := e.Sessions.List(ctx, repository.SessionFilter{Site: site, Limit: limit, After: after})
		must(t, err)
		return got
	}
	position := func(ss []*session.Session) *repository.SessionAfter {
		last := ss[len(ss)-1]
		return &repository.SessionAfter{StartedAt: last.StartedAt(), ID: last.ID()}
	}
	first := page(2, nil)                                                                   // 5, 4
	must(t, e.Sessions.Save(ctx, signedOn(t, 6, 6, "A-6", created.Add(5*time.Minute)), 0))  // ahead of the cursor: not read yet
	must(t, e.Sessions.Save(ctx, signedOn(t, 7, 7, "A-7", created.Add(50*time.Minute)), 0)) // behind it: newer than the first page
	second := page(2, position(first))
	third := page(10, position(second))
	got := append(append(sessionIDs(first), sessionIDs(second)...), sessionIDs(third)...)
	if want := sids(5, 4, 3, 6, 2, 1); !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %v, want %v", got, want)
	}
}

func sessionListFilters(t *testing.T, e Env) {
	ctx := context.Background()
	seedHistory(t, e)
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH2", 6, 6, "A-6", created), 0))
	again := signedOn(t, 7, 1, "A-9", created.Add(40*time.Minute)) // unit 1 again, the session of its first unit ended
	must(t, e.Sessions.Save(ctx, again, 0))
	for name, c := range map[string]struct {
		f    repository.SessionFilter
		want []shared.SessionID
	}{
		"active":                {repository.SessionFilter{Site: site, Status: session.StatusActive, Limit: 10}, sids(7, 5, 3, 2)},
		"ended":                 {repository.SessionFilter{Site: site, Status: session.StatusEnded, Limit: 10}, sids(4, 1)},
		"an associate":          {repository.SessionFilter{Site: site, Associate: "A-3", Limit: 10}, sids(3)},
		"a unit, whole history": {repository.SessionFilter{Site: site, UnitID: unitID(1), Limit: 10}, sids(7, 1)},
		"a unit and active":     {repository.SessionFilter{Site: site, UnitID: unitID(1), Status: session.StatusActive, Limit: 10}, sids(7)},
		"another site":          {repository.SessionFilter{Site: "WH2", Limit: 10}, sids(6)},
		"a site with none":      {repository.SessionFilter{Site: "WH3", Limit: 10}, sids()},
		"an unknown associate":  {repository.SessionFilter{Site: site, Associate: "nobody", Limit: 10}, sids()},
	} {
		got, err := e.Sessions.List(ctx, c.f)
		if err != nil || !reflect.DeepEqual(sessionIDs(got), c.want) {
			t.Fatalf("%s: List = %v, %v; want %v", name, sessionIDs(got), err, c.want)
		}
	}
}

func sessionListInvalid(t *testing.T, e Env) {
	for name, f := range map[string]repository.SessionFilter{
		"no limit": {Site: site}, "negative limit": {Site: site, Limit: -1}, "no site": {Limit: 10},
	} {
		if _, err := e.Sessions.List(context.Background(), f); !errors.Is(err, repository.ErrInvalidFilter) {
			t.Fatalf("%s: List = %v, want ErrInvalidFilter", name, err)
		}
	}
}

// The active list is oldest first, holds ACTIVE sessions only, of the site only, started at or before the bound.
func sessionListActive(t *testing.T, e Env) {
	ctx := context.Background()
	seedHistory(t, e)
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH2", 6, 6, "A-6", created), 0))
	for name, c := range map[string]struct {
		f    repository.ActiveFilter
		want []shared.SessionID
	}{
		"all active, oldest first":  {repository.ActiveFilter{Site: site, StartedAtOrBefore: created.Add(time.Hour), Limit: 10}, sids(2, 3, 5)},
		"the bound is inclusive":    {repository.ActiveFilter{Site: site, StartedAtOrBefore: created.Add(10 * time.Minute), Limit: 10}, sids(2, 3)},
		"a bound before every one":  {repository.ActiveFilter{Site: site, StartedAtOrBefore: created.Add(-time.Second), Limit: 10}, sids()},
		"a limit cuts the newest":   {repository.ActiveFilter{Site: site, StartedAtOrBefore: created.Add(time.Hour), Limit: 2}, sids(2, 3)},
		"another site, its own one": {repository.ActiveFilter{Site: "WH2", StartedAtOrBefore: created.Add(time.Hour), Limit: 10}, sids(6)},
	} {
		got, err := e.Sessions.ListActive(ctx, c.f)
		if err != nil || !reflect.DeepEqual(sessionIDs(got), c.want) {
			t.Fatalf("%s: ListActive = %v, %v; want %v", name, sessionIDs(got), err, c.want)
		}
	}
}

func sessionListActiveInvalid(t *testing.T, e Env) {
	for name, f := range map[string]repository.ActiveFilter{
		"no limit": {Site: site, StartedAtOrBefore: created}, "negative limit": {Site: site, StartedAtOrBefore: created, Limit: -1},
		"no site": {StartedAtOrBefore: created, Limit: 10},
	} {
		if _, err := e.Sessions.ListActive(context.Background(), f); !errors.Is(err, repository.ErrInvalidFilter) {
			t.Fatalf("%s: ListActive = %v, want ErrInvalidFilter", name, err)
		}
	}
}

// The sites with an ACTIVE session, each once, in bytewise order; a site whose sessions all ended is not listed.
func sessionActiveSites(t *testing.T, e Env) {
	ctx := context.Background()
	if got, err := e.Sessions.ActiveSites(ctx); err != nil || len(got) != 0 {
		t.Fatalf("ActiveSites of an empty store = %v, %v", got, err)
	}
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH2", 1, 1, "A-1", created), 0))
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH1", 2, 2, "A-2", created), 0))
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH2", 3, 3, "A-3", created), 0))
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH10", 4, 4, "A-4", created), 0))
	done := signedOnAt(t, "WH3", 5, 5, "A-5", created)
	ended(t, done, created.Add(time.Hour), session.ReasonOperator)
	must(t, e.Sessions.Save(ctx, done, 0))
	got, err := e.Sessions.ActiveSites(ctx)
	if want := []shared.SiteCode{"WH1", "WH10", "WH2"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ActiveSites = %v, %v; want %v", got, err, want)
	}
}

// CountActive counts the ACTIVE sessions of every site: an ended session is not counted, and an empty store has none.
func sessionCountActive(t *testing.T, e Env) {
	ctx := context.Background()
	if got, err := e.Sessions.CountActive(ctx); err != nil || got != 0 {
		t.Fatalf("CountActive of an empty store = %d, %v", got, err)
	}
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH2", 1, 1, "A-1", created), 0))
	must(t, e.Sessions.Save(ctx, signedOnAt(t, "WH1", 2, 2, "A-2", created), 0))
	done := signedOnAt(t, "WH3", 3, 3, "A-3", created)
	ended(t, done, created.Add(time.Hour), session.ReasonOperator)
	must(t, e.Sessions.Save(ctx, done, 0))
	if got, err := e.Sessions.CountActive(ctx); err != nil || got != 2 {
		t.Fatalf("CountActive = %d, %v; want 2 (the ended session is not counted)", got, err)
	}
}
