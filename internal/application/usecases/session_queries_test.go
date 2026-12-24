package usecases_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func TestGetActiveSessionForUnit(t *testing.T) {
	f, id := signedOnFixture(t)
	ctx := context.Background()
	got, err := f.svc.GetActiveSessionForUnit(ctx, site, "RT-01")
	if err != nil || got.ID != id || got.Status != "ACTIVE" {
		t.Fatalf("GetActiveSessionForUnit = %+v, %v", got, err)
	}
	f.register("RT-02", "reach-truck")
	_, err = f.svc.GetActiveSessionForUnit(ctx, site, "RT-02")
	isErr(t, "a unit nobody is on", err, usecases.ErrNoActiveSession)
	wantSlug(t, "a unit nobody is on", err, "no-active-session")
	_, err = f.svc.GetActiveSessionForUnit(ctx, site, "RT-99")
	wantSlug(t, "an unknown unit", err, "not-found")
	_, err = f.svc.GetActiveSessionForUnit(ctx, "", "RT-01")
	wantSlug(t, "a malformed site", err, "invalid-unit")
}

// listFixture has five sessions at the site, one every ten minutes, the first three ended; units RT-1..RT-5 and
// associates A-1..A-5, session n on unit n by associate n.
func listFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.withTruckType()
	ctx := context.Background()
	for n := 1; n <= 5; n++ {
		code := fmt.Sprintf("RT-%d", n)
		f.register(code, "reach-truck")
		on, err := f.signOnAs(code, fmt.Sprintf("A-%d", n))
		f.must(err)
		if n <= 3 {
			_, err = f.svc.SignOff(ctx, on.Session.ID, "")
			f.must(err)
		}
		f.clock.Advance(10 * time.Minute)
	}
	return f
}

func sessionCodes(p []string) string { return fmt.Sprint(p) }

func TestListSessionsFiltersAndOrder(t *testing.T) {
	f := listFixture(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		q    usecases.ListSessionsQuery
		want string
	}{
		"newest first":    {usecases.ListSessionsQuery{Site: site}, "[RT-5 RT-4 RT-3 RT-2 RT-1]"},
		"active only":     {usecases.ListSessionsQuery{Site: site, Status: "ACTIVE"}, "[RT-5 RT-4]"},
		"ended only":      {usecases.ListSessionsQuery{Site: site, Status: "ENDED"}, "[RT-3 RT-2 RT-1]"},
		"an associate":    {usecases.ListSessionsQuery{Site: site, AssociateID: "A-2"}, "[RT-2]"},
		"what am I on":    {usecases.ListSessionsQuery{Site: site, AssociateID: "A-4", Status: "ACTIVE"}, "[RT-4]"},
		"nobody active":   {usecases.ListSessionsQuery{Site: site, AssociateID: "A-1", Status: "ACTIVE"}, "[]"},
		"a unit":          {usecases.ListSessionsQuery{Site: site, UnitCode: "RT-3"}, "[RT-3]"},
		"another site":    {usecases.ListSessionsQuery{Site: "WH9"}, "[]"},
		"an unknown mate": {usecases.ListSessionsQuery{Site: site, AssociateID: "nobody"}, "[]"},
	} {
		page, err := f.svc.ListSessions(ctx, c.q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var codes []string
		for _, s := range page.Items {
			codes = append(codes, s.UnitCode)
		}
		if got := sessionCodes(codes); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestListSessionsPagesWithoutGapsOrRepeats(t *testing.T) {
	f := listFixture(t)
	ctx := context.Background()
	var seen []string
	cursor := ""
	for pages := 0; ; pages++ {
		page, err := f.svc.ListSessions(ctx, usecases.ListSessionsQuery{Site: site, Limit: 2, Cursor: cursor})
		f.must(err)
		for _, s := range page.Items {
			seen = append(seen, s.UnitCode)
		}
		if pages > 5 {
			t.Fatalf("still paging after %d pages: %v", pages, seen)
		}
		if page.NextCursor == "" {
			if pages != 2 {
				t.Fatalf("%d pages, want 3", pages+1)
			}
			break
		}
		cursor = page.NextCursor
	}
	if got := sessionCodes(seen); got != "[RT-5 RT-4 RT-3 RT-2 RT-1]" {
		t.Fatalf("paged sessions = %s", got)
	}
}

func TestListSessionsRefusals(t *testing.T) {
	f := listFixture(t)
	ctx := context.Background()
	other, err := f.svc.ListSessions(ctx, usecases.ListSessionsQuery{Site: site, Limit: 1})
	f.must(err)
	for name, c := range map[string]struct {
		q    usecases.ListSessionsQuery
		slug string
	}{
		"no site":                   {usecases.ListSessionsQuery{}, "invalid-unit"},
		"a status that is not one":  {usecases.ListSessionsQuery{Site: site, Status: "OPEN"}, "invalid-query"},
		"a limit above the maximum": {usecases.ListSessionsQuery{Site: site, Limit: 501}, "invalid-query"},
		"a negative limit":          {usecases.ListSessionsQuery{Site: site, Limit: -1}, "invalid-query"},
		"a cursor of nothing":       {usecases.ListSessionsQuery{Site: site, Cursor: "junk"}, "invalid-query"},
		"a cursor of another list":  {usecases.ListSessionsQuery{Site: site, Cursor: mustCursor(t, f)}, "invalid-query"},
		"a malformed associate":     {usecases.ListSessionsQuery{Site: site, AssociateID: " "}, "invalid-associate-id"},
		"a unit that is unknown":    {usecases.ListSessionsQuery{Site: site, UnitCode: "RT-99"}, "not-found"},
	} {
		_, err := f.svc.ListSessions(ctx, c.q)
		wantSlug(t, name, err, c.slug)
	}
	if other.NextCursor == "" {
		t.Fatal("a page of one of five has no next page")
	}
}

// mustCursor is the cursor of the unit list, which the session list must not accept.
func mustCursor(t *testing.T, f *fixture) string {
	t.Helper()
	page, err := f.svc.ListUnits(context.Background(), usecases.ListUnitsQuery{Site: site, Limit: 1})
	f.must(err)
	return page.NextCursor
}
