//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// The real binary over a real Postgres: it serves the pinned tool set, answers a call, refuses a bad argument, answers
// /healthz, issues no session id, and changes no row of any table (ADR 0014).

const site = "WH1"

// seed writes a world through the write use cases on a read-write pool (test-only wiring: the MCP binary has no write
// seam): a checklist, two types, three units, a policy, an inspection, one session and one unit out of service. Every
// table cmd/api owns gets a row, so a write by the MCP binary to any of them changes a fingerprint.
func seed(t *testing.T, url string) string {
	t.Helper()
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	svc := usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: postgres.NewUnitOfWork(pool),
		Clock: system.Clock{}, Ids: system.NewIDGenerator(), Events: postgres.NewOutboxWriter(pool, events.Encoder{}),
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = svc.PublishTemplate(ctx, usecases.TemplateInput{ID: "pre-use", Version: 1, Title: "Pre-use check", Items: []usecases.ItemInput{{Code: "horn", Text: "The horn sounds", Required: true}}})
	must(err)
	_, err = svc.DefineType(ctx, usecases.TypeInput{Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:LIFT_HIGH"},
		MaxLoadKg: 1600, Positions: 1, LicenceQualification: "reach-truck", RequiresPreUseCheck: true, ChecklistTemplateID: "pre-use", ChecklistTemplateVersion: 1})
	must(err)
	_, err = svc.DefineType(ctx, usecases.TypeInput{Code: "cart", Name: "Picking cart", Class: "MOBILE_AID"})
	must(err)
	for _, u := range []struct{ code, typ string }{{"RT-01", "reach-truck"}, {"RT-02", "reach-truck"}, {"CT-01", "cart"}} {
		_, err = svc.RegisterUnit(ctx, site, u.code, u.typ)
		must(err)
	}
	_, err = svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: site, PreUseGate: true, InspectionValidityHours: 8, SessionMaxHours: 12})
	must(err)
	_, err = svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{Site: site, UnitCode: "RT-02", AssociateID: "A-9", TemplateVersion: 1, Answers: map[string]string{"horn": "OK"}})
	must(err)
	signedOn, err := svc.SignOn(ctx, usecases.SignOnInput{Site: site, UnitCode: "RT-02", AssociateID: "A-1", StationID: "ST-7"})
	must(err)
	_, err = svc.TakeUnitOutOfService(ctx, site, "CT-01", "REPAIR")
	must(err)
	// the outbox, the idempotency store and the licence feed are tables of cmd/api too
	must(postgres.NewLicenceFeed(pool).RecordApplied(ctx, time.Now().UTC()))
	_, err = pool.Exec(ctx, `INSERT INTO idempotency_keys (key, fingerprint, status, content_type, body, created_at) VALUES ('k-1', 'f', 200, 'application/json', '{}', now())`)
	must(err)
	return signedOn.Session.ID
}

// fingerprints is every public table's row count and md5 over its rows in a stable order: any INSERT, UPDATE or DELETE
// changes it (a row count alone misses an UPDATE).
func fingerprints(t *testing.T, url string) map[string]string {
	t.Helper()
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	rows, err := pool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY tablename`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if len(tables) < 10 {
		t.Fatalf("the public tables are %v: the fingerprint would prove little", tables)
	}
	out := map[string]string{}
	for _, table := range tables {
		var n int
		var sum string
		q := fmt.Sprintf(`SELECT count(*), coalesce(md5(string_agg(t::text, '|' ORDER BY t::text)), '') FROM %q t`, table)
		if err := pool.QueryRow(ctx, q).Scan(&n, &sum); err != nil {
			t.Fatalf("fingerprint %s: %v", table, err)
		}
		out[table] = fmt.Sprintf("%d:%s", n, sum)
	}
	return out
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// waitHealthy polls /healthz until it answers 200 or the deadline passes, reporting what it last saw.
func waitHealthy(t *testing.T, base string) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	last := "no attempt"
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		resp, err := client.Get(base + "/healthz")
		if err != nil {
			last = err.Error()
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return
		}
		last = resp.Status
	}
	t.Fatalf("%s/healthz never answered 200: %s", base, last)
}

// boot starts run on a free port against url and returns its base URL; the process is stopped when the test ends.
func bootOn(t *testing.T, vars map[string]string) string {
	t.Helper()
	addr := freeAddr(t)
	vars["MCP_ADDR"] = addr
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, io.Discard, env(vars)) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the server stopped with %v", err)
		}
	})
	waitHealthy(t, "http://"+addr)
	return "http://" + addr
}

// goldenToolNames is the tool set pinned by the adapter's registry golden.
func goldenToolNames(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../internal/adapters/inbound/mcp/testdata/tool_registry.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var tools []struct{ Name string }
	if err := json.Unmarshal(b, &tools); err != nil || len(tools) == 0 {
		t.Fatalf("golden = %v %v", tools, err)
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func client(t *testing.T, base string) *sdk.ClientSession {
	t.Helper()
	s, err := sdk.NewClient(&sdk.Implementation{Name: "it", Version: "1"}, nil).
		Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: base + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func callTool(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*sdk.TextContent).Text, res.IsError
}

func exerciseEveryRead(t *testing.T, base, sessionID string) {
	t.Helper()
	s := client(t, base)
	listed, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tool := range listed.Tools {
		got = append(got, tool.Name)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(goldenToolNames(t), ",") {
		t.Fatalf("tools/list = %v, the golden pins %v", got, goldenToolNames(t))
	}
	for name, args := range map[string]map[string]any{
		"list_equipment_units":           {"site": site},
		"get_equipment_unit":             {"site": site, "unit_code": "RT-02"},
		"list_active_equipment_sessions": {"site": site},
		"get_equipment_session":          {"session_id": sessionID},
		"get_site_equipment_policy":      {"site": site},
		"get_checklist_template":         {"template_id": "pre-use", "version": 1},
	} {
		if text, isErr := callTool(t, s, name, args); isErr {
			t.Fatalf("%s = %s", name, text)
		}
	}
	if _, err := s.ReadResource(context.Background(), &sdk.ReadResourceParams{URI: "warehouse://equipment-management/sites/WH1/policy"}); err != nil {
		t.Fatalf("read the policy resource: %v", err)
	}
	if _, err := s.GetPrompt(context.Background(), &sdk.GetPromptParams{Name: "explain_sign_on_refusal", Arguments: map[string]string{"site": site, "unit_code": "RT-02"}}); err != nil {
		t.Fatalf("get the prompt: %v", err)
	}
}

func TestTheBinaryServesTheRealDatabaseAndRefusesABadArgument(t *testing.T) {
	url := pgtest.URL(t)
	sessionID := seed(t, url)
	base := bootOn(t, map[string]string{"DATABASE_URL": url})
	exerciseEveryRead(t, base, sessionID)
	s := client(t, base)
	if text, isErr := callTool(t, s, "get_equipment_unit", map[string]any{"site": site, "unit_code": "RT-02"}); isErr || !strings.Contains(text, `"status":"IN_USE"`) || !strings.Contains(text, `"type_code":"reach-truck"`) {
		t.Fatalf("get_equipment_unit = %s (error %v)", text, isErr)
	}
	if text, isErr := callTool(t, s, "get_equipment_unit", map[string]any{"site": site, "unit_code": "RT-99"}); !isErr || !strings.HasPrefix(text, "not-found:") {
		t.Fatalf("an unknown unit = %s (error %v), want not-found", text, isErr)
	}
	if res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: "list_equipment_units", Arguments: map[string]any{"site": site, "status": "FLYING"}}); err == nil && !res.IsError {
		t.Fatalf("an unknown status was accepted: %+v", res)
	}
	// stateless: a bare tools/call answers without a session and issues no Mcp-Session-Id
	req, _ := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Mcp-Session-Id") != "" {
		t.Fatalf("a bare tools/list = %d with session %q", resp.StatusCode, resp.Header.Get("Mcp-Session-Id"))
	}
}

// Nothing the binary does changes a row: every public table's fingerprint is the same after every read.
func TestTheBinaryWritesNothingToAnyTable(t *testing.T) {
	url := pgtest.URL(t)
	sessionID := seed(t, url)
	before := fingerprints(t, url)
	base := bootOn(t, map[string]string{"DATABASE_URL": url})
	exerciseEveryRead(t, base, sessionID)
	for table, want := range before {
		if got := fingerprints(t, url)[table]; got != want {
			t.Errorf("table %s changed while the MCP binary read: %s -> %s", table, want, got)
		}
	}
	nonEmpty := 0
	for _, v := range before {
		if !strings.HasPrefix(v, "0:") {
			nonEmpty++
		}
	}
	if nonEmpty < 8 {
		t.Fatalf("only %d tables hold a row: the fingerprint would prove little (%v)", nonEmpty, before)
	}
}

// The read pool dials DATABASE_URL (the pooler in the cluster), never the direct MIGRATIONS_DATABASE_URL: the backends
// of each carry their own application_name.
func TestTheReadPoolDialsDatabaseURLNotTheMigrationsDSN(t *testing.T) {
	url := pgtest.URL(t)
	sessionID := seed(t, url)
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	base := bootOn(t, map[string]string{"DATABASE_URL": url + sep + "application_name=mcp-reads", "MIGRATIONS_DATABASE_URL": url + sep + "application_name=mcp-migrate"})
	exerciseEveryRead(t, base, sessionID)
	pool, err := postgres.NewPool(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var n int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && n == 0; time.Sleep(100 * time.Millisecond) {
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE application_name = 'mcp-reads'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
	}
	if n == 0 {
		t.Fatal("no backend with application_name mcp-reads: the read pool did not dial DATABASE_URL")
	}
}
