//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
)

// explain returns the plan of the statement with the arguments bound. With ordered set, the planner may not sort,
// scan the table or read a bitmap, so the plan shows whether an index can hand out the rows in the listing's order at
// all: on a small table the planner is free to prefer a sort of a few rows, and that is not what this test is for.
func explain(t *testing.T, w *world, ordered bool, sql string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	tx, err := w.pool.Begin(ctx)
	w.must(err)
	defer func() { _ = tx.Rollback(ctx) }()
	if ordered {
		_, err = tx.Exec(ctx, `SET LOCAL enable_sort = off; SET LOCAL enable_seqscan = off; SET LOCAL enable_bitmapscan = off`)
		w.must(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN "+sql, args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		w.must(rows.Scan(&line))
		plan = append(plan, line)
	}
	w.must(rows.Err())
	return strings.Join(plan, "\n")
}

// The listings and the lookups the use cases make are served by the indexes the migrations create, in the order the
// listing sorts by and with no sort node, on a table large enough for the planner to prefer an index. A listing that
// fell back to a scan and a sort would pass every other test and slow every page.
func TestTheListingsAreServedByTheirIndexesInSortOrder(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	for _, s := range []string{
		`INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version)
			SELECT 'type-' || i, 'T', 'MOBILE_AID', '{}', false, 1 FROM generate_series(1, 200) i`,
		`INSERT INTO equipment_units (id, site, code, type_code, status, version)
			SELECT 'u' || lpad(i::text, 6, '0'), 'S' || (i % 5), 'C-' || lpad(i::text, 6, '0'), 'type-' || (i % 200 + 1), 'AVAILABLE', 1 FROM generate_series(1, 6000) i`,
		`INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, ended_at, ended_reason, version)
			SELECT 's' || lpad(i::text, 6, '0'), 'u' || lpad(i::text, 6, '0'), 'S' || (i % 5), 'C-' || i, 'type-1', 'a' || i, '{}',
			       CASE WHEN i % 2 = 0 THEN 'ACTIVE' ELSE 'ENDED' END, now() - (i || ' minutes')::interval,
			       CASE WHEN i % 2 = 0 THEN NULL ELSE now() - (i || ' minutes')::interval + interval '1 minute' END,
			       CASE WHEN i % 2 = 0 THEN '' ELSE 'OPERATOR' END,
			       CASE WHEN i % 2 = 0 THEN 1 ELSE 2 END FROM generate_series(1, 6000) i`,
		`INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, recorded_at)
			SELECT 'i' || lpad(i::text, 6, '0'), 'u' || lpad((i % 50 + 1)::text, 6, '0'), 'S1', 'pre-use', 1, 'a1', '{}', 'PASS', now() - (i || ' minutes')::interval FROM generate_series(1, 6000) i`,
		`INSERT INTO checklist_templates (template_id, version, title, items, published_at)
			SELECT 'tpl-' || lpad(i::text, 5, '0'), v, 'T', '[{"code":"a","text":"t","required":true,"allow_not_applicable":false}]'::jsonb, now()
			FROM generate_series(1, 700) i, generate_series(1, 3) v`,
		`ANALYZE`,
	} {
		if _, err := w.pool.Exec(ctx, s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	after := time.Now()
	for _, c := range []struct {
		name    string
		ordered bool
		sql     string
		args    []any
		index   string
		sorts   bool // the listing may sort: it returns a handful of sites
	}{
		// The primary key holds the versions of an id ascending and the latest is wanted: the planner reads the ids in index
		// order and sorts only the few versions of one id (an incremental sort), never the table.
		{"the latest template of each id, by id", true, postgres.ListLatestTemplatesSQL, []any{"tpl-00100", 50}, "checklist_templates_pkey", true},
		{"units of a site by code", true, postgres.ListUnitsSQL, []any{"S1", "", "", "C-000100", 50}, "equipment_units_natural_key", false},
		{"units of a site by status", true, postgres.ListUnitsSQL, []any{"S1", "", "AVAILABLE", "", 50}, "equipment_units_natural_key", false},
		{"any unit of a type", false, postgres.AnyUnitOfTypeSQL, []any{"type-3"}, "equipment_units_type", false},
		{"sessions of a site, newest first", true, postgres.ListSessionsSQL, []any{"S1", "", "", "", 50}, "equipment_sessions_by_site", false},
		{"sessions of a site after a position", true, postgres.ListSessionsAfterSQL, []any{"S1", "", "", "", 50, after.Add(-time.Hour), "s000100"}, "equipment_sessions_by_site", false},
		{"the sweep's candidates, oldest first", false, postgres.ListActiveSessionsSQL, []any{"S1", after, 100}, "equipment_sessions_sweep", false},
		// Any of the three partial indexes of the active sessions holds every site; which one is the planner's choice.
		{"the sites with an active session", false, postgres.ActiveSitesSQL, nil, "using equipment_sessions_", true},
		{"the active session of a unit", false, postgres.ActiveSessionByUnitSQL, []any{"u000300"}, "equipment_sessions_one_active_per_unit", false},
		{"the active session of an associate", false, postgres.ActiveSessionByAssociateSQL, []any{"a300"}, "equipment_sessions_one_active_per_associate", false},
		{"inspections of a unit, newest first", true, postgres.ListInspectionsSQL, []any{"u000007", 50}, "inspections_by_unit", false},
		{"inspections of a unit after a position", true, postgres.ListInspectionsAfterSQL, []any{"u000007", 50, after.Add(-time.Hour), "i000100"}, "inspections_by_unit", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			plan := explain(t, w, c.ordered, c.sql, c.args...)
			if !strings.Contains(plan, c.index) {
				t.Fatalf("the plan does not use %s:\n%s", c.index, plan)
			}
			if (!c.sorts && strings.Contains(plan, "Sort")) || strings.Contains(plan, "Seq Scan") {
				t.Fatalf("the plan sorts or scans the table:\n%s", plan)
			}
		})
	}
}
