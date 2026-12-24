package postgres

import (
	"context"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/claudioed/equipment-management/migrations"
)

func TestMigrationsURLPrefersTheDirectURL(t *testing.T) {
	for _, c := range []struct{ database, direct, want string }{
		{"postgres://pooled/db", "", "postgres://pooled/db"},
		{"postgres://pooled/db", "postgres://direct/db", "postgres://direct/db"},
		{"", "postgres://direct/db", "postgres://direct/db"},
	} {
		if got := MigrationsURL(c.database, c.direct); got != c.want {
			t.Errorf("MigrationsURL(%q, %q) = %q, want %q", c.database, c.direct, got, c.want)
		}
	}
}

// The embedded files are numbered from 0001 without a gap, each number has an up and a down, and a name says what the
// migration is. A file that breaks the pattern would be skipped by golang-migrate without a word.
func TestEmbeddedMigrationsArePairedAndNumberedWithoutGaps(t *testing.T) {
	name := regexp.MustCompile(`^(\d{4})_[a-z][a-z_]*\.(up|down)\.sql$`)
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	ups, downs := map[int]bool{}, map[int]bool{}
	for _, e := range entries {
		if e.Name() == "migrations.go" {
			continue
		}
		m := name.FindStringSubmatch(e.Name())
		if m == nil {
			t.Fatalf("%s does not follow NNNN_name.up.sql / NNNN_name.down.sql", e.Name())
		}
		n, _ := strconv.Atoi(m[1])
		if m[2] == "up" {
			ups[n] = true
		} else {
			downs[n] = true
		}
		body, err := fs.ReadFile(migrations.FS, e.Name())
		if err != nil || strings.TrimSpace(string(body)) == "" {
			t.Fatalf("%s is empty: %v", e.Name(), err)
		}
	}
	if len(ups) == 0 {
		t.Fatal("no migrations embedded")
	}
	for n := 1; n <= len(ups); n++ {
		if !ups[n] || !downs[n] {
			t.Fatalf("migration %04d lacks its up or its down (ups %v, downs %v)", n, ups, downs)
		}
	}
	if len(downs) != len(ups) {
		t.Fatalf("%d ups and %d downs", len(ups), len(downs))
	}
}

func TestNewPoolRefusesAnUnparsableURL(t *testing.T) {
	if _, err := NewPool(context.Background(), "postgres://user:pass@host:notaport/db"); err == nil {
		t.Fatal("NewPool accepted a URL with a bad port")
	}
}
