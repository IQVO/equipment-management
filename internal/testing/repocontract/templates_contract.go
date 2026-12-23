package repocontract

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
)

// RunTemplateRepoContract runs the contract of ports.TemplateRepo.
func RunTemplateRepoContract(t *testing.T, f Factory) {
	t.Helper()
	for name, fn := range map[string]func(*testing.T, Env){
		"templates-miss-is-not-found": templateMiss, "templates-round-trip": templateRoundTrip,
		"templates-a-published-version-is-never-replaced": templateAddTwice, "templates-latest-is-the-highest-version": templateLatest,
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
