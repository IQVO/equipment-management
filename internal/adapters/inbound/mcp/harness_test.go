package mcp_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	inboundmcp "github.com/claudioed/equipment-management/internal/adapters/inbound/mcp"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

var t0 = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

const siteWH1 = "WH1"

// realReader is usecases.NewReader (the Reads cmd/mcp wires) over the memory repositories of a world seeded through
// the write use cases: one checklist, a reach truck type that needs a check and a cart type, three units at WH1
// (RT-01 inspected and available, RT-02 signed on to by A-1 at station ST-7, CT-01 out of service for REPAIR) and the
// policy of WH1 (pre-use gate on, 8 hours).
func realReader(t *testing.T) (*usecases.Reader, string) {
	t.Helper()
	ctx := context.Background()
	store, clock := memory.NewStore(), memory.NewFixedClock(t0)
	svc := usecases.NewService(usecases.Deps{
		Types: store.Types(), Units: store.Units(), Templates: store.Templates(), Inspections: store.Inspections(), Policies: store.Policies(),
		Sessions: store.Sessions(), Licences: store.Licences(), Feed: store.Feed(), UoW: store, Clock: clock, Ids: memory.NewSeqIds(), Events: store,
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := svc.PublishTemplate(ctx, usecases.TemplateInput{ID: "pre-use", Version: 1, Title: "Pre-use check", Items: []usecases.ItemInput{
		{Code: "horn", Text: "The horn sounds", Required: true}, {Code: "brakes", Text: "The brakes hold", Required: true, AllowNotApplicable: true}}})
	must(err)
	_, err = svc.DefineType(ctx, usecases.TypeInput{Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"access:LIFT_HIGH", "hu:pallet"},
		MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 1, LicenceQualification: "reach-truck", RequiresPreUseCheck: true, ChecklistTemplateID: "pre-use", ChecklistTemplateVersion: 1})
	must(err)
	_, err = svc.DefineType(ctx, usecases.TypeInput{Code: "cart", Name: "Picking cart", Class: "MOBILE_AID"})
	must(err)
	for _, u := range []struct{ code, typ string }{{"RT-01", "reach-truck"}, {"RT-02", "reach-truck"}, {"CT-01", "cart"}} {
		_, err = svc.RegisterUnit(ctx, siteWH1, u.code, u.typ)
		must(err)
	}
	_, err = svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: siteWH1, PreUseGate: true, InspectionValidityHours: 8, SessionMaxHours: 12})
	must(err)
	pass := map[string]string{"horn": "OK", "brakes": "OK"}
	for _, code := range []string{"RT-01", "RT-02"} {
		_, err = svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{Site: siteWH1, UnitCode: code, AssociateID: "A-9", TemplateVersion: 1, Answers: pass})
		must(err)
	}
	_, err = svc.SignOn(ctx, usecases.SignOnInput{Site: siteWH1, UnitCode: "RT-02", AssociateID: "A-1", StationID: "ST-7"})
	must(err)
	_, err = svc.TakeUnitOutOfService(ctx, siteWH1, "CT-01", "REPAIR")
	must(err)
	page, err := svc.ListSessions(ctx, usecases.ListSessionsQuery{Site: siteWH1, Status: "ACTIVE"})
	must(err)
	if len(page.Items) != 1 {
		t.Fatalf("the seed has %d active sessions, want 1", len(page.Items))
	}
	return usecases.NewReader(usecases.ReadDeps{Units: store.Units(), Policies: store.Policies(), Sessions: store.Sessions(), Templates: store.Templates()}), page.Items[0].ID
}

// connect serves reads over the SDK's in-memory transport and returns the client session.
func connect(t *testing.T, reads inboundmcp.Reads) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	server := inboundmcp.NewServer(inboundmcp.Deps{Reads: reads})
	serverT, clientT := sdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// session is a client over the real reader of the seeded world, and the id of its one active session.
func session(t *testing.T) (*sdk.ClientSession, string) {
	t.Helper()
	reads, id := realReader(t)
	return connect(t, reads), id
}

// plainJSON round-trips a payload through encoding/json into a FRESH map: go-sdk 1.9 decodes every number as
// json.Number, which a test comparing with float64 would not match.
func plainJSON(t testing.TB, in any) map[string]any {
	t.Helper()
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// call runs one tool and returns its structured content (plain JSON) or, for a tool error, {"error": text}.
func call(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		return map[string]any{"error": res.Content[0].(*sdk.TextContent).Text}, true
	}
	return plainJSON(t, res.StructuredContent), false
}
