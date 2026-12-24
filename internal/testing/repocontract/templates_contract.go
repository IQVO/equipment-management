package repocontract

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

// RunTemplateRepoContract runs the contract of ports.TemplateRepo.
func RunTemplateRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"templates-miss-is-not-found": templateMiss, "templates-round-trip": templateRoundTrip,
		"templates-a-published-version-is-never-replaced": templateAddTwice, "templates-latest-is-the-highest-version": templateLatest,
		"templates-list-latest-order-and-paging": templateListPaging, "templates-list-invalid-limit": templateListInvalid,
	} {
		t.Run(name, func(t *testing.T) { fn(t, f(t)) })
	}
}

func templateMiss(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Templates.Add(ctx, template(t, "pre-use-reach", 1)))
	if _, err := e.Templates.Get(ctx, "pre-use-reach", 2); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Get of version 2 = %v, want ErrNotFound", err)
	}
	if _, err := e.Templates.Get(ctx, "other", 1); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Get of another id = %v, want ErrNotFound", err)
	}
	if _, err := e.Templates.Latest(ctx, "other"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Latest of another id = %v, want ErrNotFound", err)
	}
}

// A template comes back equal: the author's order of items, the flags, and the instant of publication.
func templateRoundTrip(t *testing.T, e Env) {
	ctx := context.Background()
	tpl := template(t, "pre-use-reach", 1)
	must(t, e.Templates.Add(ctx, tpl))
	got, err := e.Templates.Get(ctx, "pre-use-reach", 1)
	want := tpl.Snapshot()
	if err != nil || got.Snapshot().PublishedAt.UTC() != want.PublishedAt.UTC() {
		t.Fatalf("Get = %+v, %v; want %+v", got, err, want)
	}
	gs := got.Snapshot()
	gs.PublishedAt, want.PublishedAt = want.PublishedAt.UTC(), want.PublishedAt.UTC()
	if !reflect.DeepEqual(gs, want) || gs.Items[0].Code != "horn" || gs.Items[1].Code != "mirror" {
		t.Fatalf("Get = %+v, want %+v", gs, want)
	}
}

func templateAddTwice(t *testing.T, e Env) {
	ctx := context.Background()
	must(t, e.Templates.Add(ctx, template(t, "pre-use-reach", 1)))
	if err := e.Templates.Add(ctx, template(t, "pre-use-reach", 1)); !errors.Is(err, repository.ErrConcurrentUpdate) {
		t.Fatalf("a second Add of the version = %v, want ErrConcurrentUpdate", err)
	}
}

func templateLatest(t *testing.T, e Env) {
	ctx := context.Background()
	for _, v := range []int{1, 2, 3} {
		must(t, e.Templates.Add(ctx, template(t, "pre-use-reach", v)))
	}
	must(t, e.Templates.Add(ctx, template(t, "pre-use-lift", 1)))
	if got, err := e.Templates.Latest(ctx, "pre-use-reach"); err != nil || got.Version() != 3 {
		t.Fatalf("Latest = %v, %v; want version 3", got, err)
	}
	if got, err := e.Templates.Latest(ctx, "pre-use-lift"); err != nil || got.Version() != 1 {
		t.Fatalf("Latest of the other id = %v, %v; want version 1", got, err)
	}
	if got, err := e.Templates.Get(ctx, "pre-use-reach", 2); err != nil || got.Version() != 2 {
		t.Fatalf("Get version 2 = %v, %v", got, err)
	}
}

func templateIDs(ts []*inspection.Template) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.ID().String()+"@"+strconv.Itoa(t.Version()))
	}
	return out
}

// The list holds the latest version of each template, ordered by template id bytewise (a hyphen sorts before a digit,
// a digit before a letter), page by page without a duplicate or a skip, even when templates are published between two
// pages: one behind the cursor is not seen, one ahead is, and a newer version of one already listed changes nothing.
func templateListPaging(t *testing.T, e Env) {
	ctx := context.Background()
	for _, c := range []struct {
		id       string
		versions int
	}{{"a1", 1}, {"a-cart", 3}, {"b-cart", 2}, {"0-first", 1}, {"z", 1}} {
		for v := 1; v <= c.versions; v++ {
			must(t, e.Templates.Add(ctx, template(t, c.id, v)))
		}
	}
	all, err := e.Templates.ListLatest(ctx, repository.TemplateFilter{Limit: 100})
	if want := []string{"0-first@1", "a-cart@3", "a1@1", "b-cart@2", "z@1"}; err != nil || !reflect.DeepEqual(templateIDs(all), want) {
		t.Fatalf("ListLatest = %v, %v; want %v", templateIDs(all), err, want)
	}
	first, err := e.Templates.ListLatest(ctx, repository.TemplateFilter{Limit: 2})
	if err != nil || len(first) != 2 {
		t.Fatalf("first page = %v, %v", templateIDs(first), err)
	}
	must(t, e.Templates.Add(ctx, template(t, "a-behind", 1))) // sorts before the cursor "a-cart": not part of the later pages
	must(t, e.Templates.Add(ctx, template(t, "a-d", 1)))      // sorts after it: part of them
	must(t, e.Templates.Add(ctx, template(t, "0-first", 2)))  // a newer version of a listed one: not a new row
	second, _ := e.Templates.ListLatest(ctx, repository.TemplateFilter{Limit: 2, After: first[len(first)-1].ID()})
	third, _ := e.Templates.ListLatest(ctx, repository.TemplateFilter{Limit: 10, After: second[len(second)-1].ID()})
	got := append(append(templateIDs(first), templateIDs(second)...), templateIDs(third)...)
	if want := []string{"0-first@1", "a-cart@3", "a-d@1", "a1@1", "b-cart@2", "z@1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %v, want %v", got, want)
	}
	if got, err := e.Templates.ListLatest(ctx, repository.TemplateFilter{Limit: 10, After: "z"}); err != nil || len(got) != 0 {
		t.Fatalf("after the last id = %v, %v; want an empty page", templateIDs(got), err)
	}
}

func templateListInvalid(t *testing.T, e Env) {
	for _, limit := range []int{0, -1} {
		if _, err := e.Templates.ListLatest(context.Background(), repository.TemplateFilter{Limit: limit}); !errors.Is(err, repository.ErrInvalidFilter) {
			t.Fatalf("ListLatest with limit %d = %v, want ErrInvalidFilter", limit, err)
		}
	}
}
