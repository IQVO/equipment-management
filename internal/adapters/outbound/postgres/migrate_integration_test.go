//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// allTables is every table the three migrations create, golang-migrate's own bookkeeping table aside.
var allTables = []string{
	"equipment_types", "equipment_units", "checklist_templates", "inspections",
	"site_policies", "equipment_sessions", "licence_standings", "licence_feed_state", "processed_events",
}

// latestMigration is the version of the newest migration pair in migrations/.
const latestMigration = 3

func tableExists(ctx context.Context, t *testing.T, conn *pgx.Conn, table string) bool {
	t.Helper()
	var reg *string
	if err := conn.QueryRow(ctx, `SELECT to_regclass($1)::text`, "public."+table).Scan(&reg); err != nil {
		t.Fatalf("probe %s: %v", table, err)
	}
	return reg != nil
}

func columnExists(ctx context.Context, t *testing.T, conn *pgx.Conn, table, column string) bool {
	t.Helper()
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, table, column).Scan(&n); err != nil {
		t.Fatalf("probe %s.%s: %v", table, column, err)
	}
	return n == 1
}

func TestMigrationsApplyAndAreIdempotent(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("second run must be a no-op: %v", err)
	}
	conn, ctx := connect(t, dsn)
	for _, table := range allTables {
		if !tableExists(ctx, t, conn, table) {
			t.Fatalf("table %s missing after migration", table)
		}
	}
	var version int
	if err := conn.QueryRow(ctx, `SELECT version FROM schema_migrations`).Scan(&version); err != nil || version != latestMigration {
		t.Fatalf("schema_migrations version = %d %v, want %d", version, err, latestMigration)
	}
}

// Up, all the way down, up again: the down migrations remove everything the ups created (no table, index, function
// or trigger is left) and the second up finds the database as it was before the first.
func TestMigrationsGoUpDownUp(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatal(err)
	}
	m, err := postgres.Migrator(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Down(); err != nil {
		t.Fatalf("down: %v", err)
	}
	_, _ = m.Close()
	conn, ctx := connect(t, dsn)
	for _, table := range allTables {
		if tableExists(ctx, t, conn, table) {
			t.Fatalf("table %s survived the down migrations", table)
		}
	}
	var leftovers int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relname <> 'schema_migrations' AND c.relname NOT LIKE 'schema_migrations_%'`).Scan(&leftovers); err != nil || leftovers != 0 {
		t.Fatalf("the down migrations left %d relations behind: %v", leftovers, err)
	}
	var functions int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public'`).Scan(&functions); err != nil || functions != 0 {
		t.Fatalf("the down migrations left %d functions behind: %v", functions, err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("up again after down: %v", err)
	}
	for _, table := range allTables {
		if !tableExists(ctx, t, conn, table) {
			t.Fatalf("table %s missing after the second up", table)
		}
	}
}

// Each migration steps down and up on its own and leaves the ones before it alone.
func TestEachMigrationStepsDownAndUpAlone(t *testing.T) {
	for _, c := range []struct {
		name    string
		version uint
		gone    []string // tables its down removes
		kept    []string // tables of the earlier migrations
	}{
		{"0003", 3, []string{"site_policies", "equipment_sessions", "licence_standings", "licence_feed_state", "processed_events"}, []string{"equipment_types", "equipment_units", "checklist_templates", "inspections"}},
		{"0002", 2, []string{"checklist_templates", "inspections"}, []string{"equipment_types", "equipment_units"}},
		{"0001", 1, []string{"equipment_types", "equipment_units"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			dsn := pgtest.EmptyURL(t)
			if err := postgres.RunMigrations(dsn); err != nil {
				t.Fatal(err)
			}
			m, err := postgres.Migrator(dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = m.Close() }()
			if err := m.Migrate(c.version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
				t.Fatalf("to %d: %v", c.version, err)
			}
			if err := m.Steps(-1); err != nil {
				t.Fatalf("one step down: %v", err)
			}
			conn, ctx := connect(t, dsn)
			for _, table := range c.gone {
				if tableExists(ctx, t, conn, table) {
					t.Fatalf("%s survived the down migration of %s", table, c.name)
				}
			}
			for _, table := range c.kept {
				if !tableExists(ctx, t, conn, table) {
					t.Fatalf("%s was dropped by the down migration of %s", table, c.name)
				}
			}
			if err := m.Steps(1); err != nil {
				t.Fatalf("one step up: %v", err)
			}
			for _, table := range c.gone {
				if !tableExists(ctx, t, conn, table) {
					t.Fatalf("%s missing after the up migration of %s", table, c.name)
				}
			}
		})
	}
}

// Migration 0002 adds the unit's last pass to a table 0001 made, and its down takes the column and its check away
// without losing the units.
func TestMigration0002AddsAndRemovesTheLastPassColumn(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatal(err)
	}
	m, err := postgres.Migrator(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	conn, ctx := connect(t, dsn)
	if !columnExists(ctx, t, conn, "equipment_units", "last_pass_at") {
		t.Fatal("equipment_units.last_pass_at is missing after the migrations")
	}
	if err := m.Migrate(2); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('u1', 'WH1', 'C-01', 'cart', 'AVAILABLE', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("down from 2: %v", err)
	}
	if columnExists(ctx, t, conn, "equipment_units", "last_pass_at") {
		t.Fatal("equipment_units.last_pass_at survived the down migration")
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM equipment_units`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the down migration of 0002 lost the units: %d, %v", n, err)
	}
}

// The schema carries the backstops the design relies on: the natural key, the two partial unique indexes of the
// sessions with their predicate, the sweep index, byte-order collation on the keys and timestamptz instants.
func TestMigrationsCarryTheDesignedBackstops(t *testing.T) {
	conn, ctx := connect(t, pgtest.URL(t))
	var def string
	if err := conn.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'equipment_units_natural_key'`).Scan(&def); err != nil || def != "UNIQUE (site, code)" {
		t.Fatalf("natural key constraint = %q, %v", def, err)
	}
	for _, c := range []struct{ index, columns, predicate string }{
		{"equipment_sessions_one_active_per_unit", "(unit_id)", "(status = 'ACTIVE'::text)"},
		{"equipment_sessions_one_active_per_associate", "(associate_id)", "(status = 'ACTIVE'::text)"},
		{"equipment_sessions_sweep", "(site, started_at, id)", "(status = 'ACTIVE'::text)"},
	} {
		var indexdef string
		var pred *string
		if err := conn.QueryRow(ctx, `SELECT i.indexdef, pg_get_expr(x.indpred, x.indrelid) FROM pg_indexes i JOIN pg_class c ON c.relname = i.indexname JOIN pg_index x ON x.indexrelid = c.oid WHERE i.indexname = $1`, c.index).Scan(&indexdef, &pred); err != nil {
			t.Fatalf("index %s: %v", c.index, err)
		}
		if !strings.Contains(indexdef, c.columns) || pred == nil || *pred != c.predicate {
			t.Fatalf("index %s = %q with predicate %v; want columns %s where %s", c.index, indexdef, pred, c.columns, c.predicate)
		}
	}
	for _, index := range []string{"equipment_sessions_one_active_per_unit", "equipment_sessions_one_active_per_associate"} {
		var unique bool
		if err := conn.QueryRow(ctx, `SELECT x.indisunique FROM pg_index x JOIN pg_class c ON c.oid = x.indexrelid WHERE c.relname = $1`, index).Scan(&unique); err != nil || !unique {
			t.Fatalf("index %s is not unique: %v", index, err)
		}
	}
	for _, c := range []struct{ table, column string }{
		{"equipment_types", "code"}, {"equipment_units", "id"}, {"equipment_units", "site"}, {"equipment_units", "code"}, {"equipment_units", "type_code"},
		{"inspections", "id"}, {"equipment_sessions", "id"}, {"equipment_sessions", "unit_id"}, {"equipment_sessions", "associate_id"},
		{"site_policies", "site"}, {"licence_standings", "associate_id"}, {"licence_standings", "qualification"}, {"processed_events", "event_id"},
	} {
		var got *string
		if err := conn.QueryRow(ctx, `SELECT collation_name FROM information_schema.columns WHERE table_name = $1 AND column_name = $2`, c.table, c.column).Scan(&got); err != nil || got == nil || *got != "C" {
			t.Fatalf("%s.%s collation = %v, %v; want C", c.table, c.column, got, err)
		}
	}
	for _, c := range []struct{ table, column string }{
		{"equipment_units", "out_of_service_since"}, {"equipment_units", "last_pass_at"}, {"inspections", "recorded_at"},
		{"checklist_templates", "published_at"}, {"equipment_sessions", "started_at"}, {"equipment_sessions", "ended_at"},
		{"licence_standings", "valid_from"}, {"licence_standings", "valid_until"}, {"licence_feed_state", "last_applied_at"}, {"processed_events", "processed_at"},
	} {
		var got string
		if err := conn.QueryRow(ctx, `SELECT data_type FROM information_schema.columns WHERE table_name = $1 AND column_name = $2`, c.table, c.column).Scan(&got); err != nil || got != "timestamp with time zone" {
			t.Fatalf("%s.%s is %q, %v; want timestamptz", c.table, c.column, got, err)
		}
	}
}

// No table holds a person's name or a free-text note (contracts: associates are opaque ids). The only text columns
// are codes, ids, the catalogue's own labels and the checklist author's wording, and the test lists them so a new
// one is a decision, not an accident.
func TestNoColumnHoldsAPersonOrANote(t *testing.T) {
	conn, ctx := connect(t, pgtest.URL(t))
	rows, err := conn.Query(ctx, `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name <> 'schema_migrations' AND column_name ~ '(name|note|text|comment|description|photo|image|email|phone)'
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		got = append(got, c)
	}
	// equipment_types.name is the label of a kind of equipment, not of a person.
	want := []string{"equipment_types.name"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("columns that could hold a person or a note = %v, want %v", got, want)
	}
}
