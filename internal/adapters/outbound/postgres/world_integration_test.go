//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// t0 is the instant the world starts at; the clock is moved by hand.
var t0 = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

const siteWH1 = "WH1"

// worldTables is every table a world seeds and resets, in the order of a truncate.
var worldTables = []string{
	"equipment_types", "equipment_units", "checklist_templates", "inspections", "site_policies", "equipment_sessions",
	"licence_standings", "licence_feed_state", "processed_events", "recorded_events",
}

// world is the real service over the Postgres adapters: the use cases, a clock and a sequence of ids the test
// moves and reads, and a recording sink that writes in the unit of work's transaction.
type world struct {
	t     *testing.T
	pool  *pgxpool.Pool
	svc   *usecases.Service
	clock *memory.FixedClock
	ids   *memory.SeqIds
	sink  *recordingSink
}

// deps are the ports of a world, so a test can replace one with a wrapper before it builds the service.
type deps struct {
	usecases.Deps
}

func baseDeps(pool *pgxpool.Pool, clock ports.Clock, ids ports.IDGenerator, sink ports.EventSink, uow ports.UnitOfWork) deps {
	return deps{usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: uow, Clock: clock, Ids: ids, Events: sink,
	}}
}

// newWorld returns an empty world on a fresh database.
func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldWith(t, func(d *deps) {})
}

// newWorldWith is newWorld with the ports adjusted by tweak before the service is built.
func newWorldWith(t *testing.T, tweak func(*deps)) *world {
	t.Helper()
	pool := newLeakSafePool(t)
	w := &world{t: t, pool: pool, clock: memory.NewFixedClock(t0), ids: memory.NewSeqIds(), sink: newRecordingSink(t, pool)}
	d := baseDeps(pool, w.clock, w.ids, w.sink, watched(t, pool))
	tweak(&d)
	w.svc = usecases.NewService(d.Deps)
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// seed builds the state every pairwise and race test starts from, through the use cases: a checklist, a reach truck
// type (licensed, checked) and a cart type, three trucks and three carts, a site that checks licences (the feed
// delivered once), three licensed associates, one cart out of service, and A-3 signed on to RT-02. The clock ends
// thirteen hours later, so the sweep finds A-3's session due.
func (w *world) seed() {
	w.t.Helper()
	ctx := context.Background()
	_, err := w.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: "pre-use", Version: 1, Title: "Pre-use check", Items: []usecases.ItemInput{
		{Code: "horn", Text: "The horn sounds", Required: true}, {Code: "brakes", Text: "The brakes hold", Required: true, AllowNotApplicable: true},
	}})
	w.must(err)
	_, err = w.svc.DefineType(ctx, usecases.TypeInput{
		Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:lift-high", "hu:pallet"},
		MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1, LicenceQualification: "reach-truck", RequiresPreUseCheck: true,
		ChecklistTemplateID: "pre-use", ChecklistTemplateVersion: 1,
	})
	w.must(err)
	_, err = w.svc.DefineType(ctx, usecases.TypeInput{Code: "cart", Name: "Picking cart", Class: "MOBILE_AID"})
	w.must(err)
	for _, u := range []struct{ code, typ string }{{"RT-01", "reach-truck"}, {"RT-02", "reach-truck"}, {"RT-03", "reach-truck"}, {"CT-01", "cart"}, {"CT-02", "cart"}, {"CT-03", "cart"}} {
		_, err = w.svc.RegisterUnit(ctx, siteWH1, u.code, u.typ)
		w.must(err)
	}
	_, err = w.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: "feed-probe", Qualification: "probe", ValidFrom: t0.Add(-time.Hour), Version: 1})
	w.must(err)
	_, err = w.svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: siteWH1, LicenceCheck: true, InspectionValidityHours: 8, SessionMaxHours: 12})
	w.must(err)
	for _, a := range []string{"A-1", "A-2", "A-3"} {
		_, err = w.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: a, Qualification: "reach-truck", ValidFrom: t0.Add(-time.Hour), Version: 1})
		w.must(err)
	}
	_, err = w.svc.TakeUnitOutOfService(ctx, siteWH1, "CT-02", "REPAIR")
	w.must(err)
	_, err = w.svc.SignOn(ctx, usecases.SignOnInput{Site: siteWH1, UnitCode: "RT-02", AssociateID: "A-3"})
	w.must(err)
	w.clock.Set(t0.Add(13 * time.Hour))
}

// saveSeed keeps a copy of every table, so reset can put the world back in a few statements.
func (w *world) saveSeed() {
	w.t.Helper()
	ctx := context.Background()
	for _, tbl := range worldTables {
		_, err := w.pool.Exec(ctx, fmt.Sprintf(`DROP TABLE IF EXISTS seed_%[1]s; CREATE TABLE seed_%[1]s AS TABLE %[1]s`, tbl))
		w.must(err)
	}
}

// reset puts every table back as saveSeed found it and the clock and the ids back where seed left them.
func (w *world) reset() {
	w.t.Helper()
	ctx := context.Background()
	tx, err := w.pool.Begin(ctx)
	w.must(err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `TRUNCATE `+strings.Join(worldTables, ", "))
	w.must(err)
	for _, tbl := range worldTables {
		if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %[1]s SELECT * FROM seed_%[1]s`, tbl)); err != nil {
			w.t.Fatal(err)
		}
	}
	w.must(tx.Commit(ctx))
	w.clock.Set(t0.Add(13 * time.Hour))
}

// fingerprint is the state of the world without ids and without the order rows were written in: what two runs that
// are equivalent must agree on.
func (w *world) fingerprint() string {
	w.t.Helper()
	ctx := context.Background()
	var out []string
	for _, q := range []struct{ label, sql string }{
		{"unit", `SELECT code || ' ' || status || ' v' || version || ' ' || out_of_service_reason || ' pass=' || (last_pass_at IS NOT NULL) FROM equipment_units ORDER BY code`},
		{"session", `SELECT unit_code || ' ' || associate_id || ' ' || status || ' ' || ended_reason || ' v' || version FROM equipment_sessions ORDER BY unit_code, associate_id, status, ended_reason`},
		{"licence", `SELECT associate_id || ' ' || qualification || ' revoked=' || revoked || ' v' || version FROM licence_standings ORDER BY 1`},
		{"policy", `SELECT site || ' check=' || licence_check || ' gate=' || pre_use_gate || ' v' || version FROM site_policies ORDER BY site`},
		{"type", `SELECT code || ' v' || version FROM equipment_types ORDER BY code`},
		{"inspection", `SELECT count(*)::text || ' inspections' FROM inspections`},
		{"event", `SELECT name FROM recorded_events ORDER BY name`},
	} {
		rows, err := w.pool.Query(ctx, q.sql)
		w.must(err)
		for rows.Next() {
			var line string
			w.must(rows.Scan(&line))
			out = append(out, q.label+": "+line)
		}
		w.must(rows.Err())
	}
	return strings.Join(out, "\n")
}

// invariants returns what is wrong with the state of the world, whatever order the commands ran in.
func (w *world) invariants() []string {
	w.t.Helper()
	var bad []string
	for _, c := range []struct{ what, sql string }{
		{"a unit is IN_USE without an active session, or has one without being IN_USE",
			`SELECT count(*) FROM equipment_units u WHERE (u.status = 'IN_USE') <> EXISTS (SELECT 1 FROM equipment_sessions s WHERE s.unit_id = u.id AND s.status = 'ACTIVE')`},
		{"an associate has two active sessions", `SELECT count(*) FROM (SELECT associate_id FROM equipment_sessions WHERE status = 'ACTIVE' GROUP BY associate_id HAVING count(*) > 1) x`},
		{"a unit has two active sessions", `SELECT count(*) FROM (SELECT unit_id FROM equipment_sessions WHERE status = 'ACTIVE' GROUP BY unit_id HAVING count(*) > 1) x`},
		{"an associate whose licence is revoked is signed on to a licensed type",
			`SELECT count(*) FROM equipment_sessions s JOIN equipment_types t ON t.code = s.type_code JOIN licence_standings l ON l.associate_id = s.associate_id AND l.qualification = t.licence_qualification
			 JOIN site_policies p ON p.site = s.site WHERE s.status = 'ACTIVE' AND p.licence_check AND l.revoked`},
		{"a session on a unit that is out of service is still active", `SELECT count(*) FROM equipment_sessions s JOIN equipment_units u ON u.id = s.unit_id WHERE s.status = 'ACTIVE' AND u.status = 'OUT_OF_SERVICE'`},
	} {
		var n int
		w.must(w.pool.QueryRow(context.Background(), c.sql).Scan(&n))
		if n != 0 {
			bad = append(bad, fmt.Sprintf("%s (%d)", c.what, n))
		}
	}
	return bad
}

// outcome names what a command returned: ok, the slug of its refusal, or the raw error when it is none of the
// catalogue's (a deadlock, a timeout, a lock-order refusal: nothing a client could be told).
func outcome(err error) string {
	if err == nil {
		return "ok"
	}
	if p, ok := usecases.Describe(err); ok {
		return p.Slug
	}
	return "UNEXPECTED " + err.Error()
}
