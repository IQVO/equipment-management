package mcp_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	inboundmcp "github.com/claudioed/equipment-management/internal/adapters/inbound/mcp"
)

// The same server over real Streamable HTTP (Handler), STATELESS: no Mcp-Session-Id is ever issued, a tools/list and a
// tools/call work without a prior initialize, a legacy initialize still answers, and an Authorization header changes
// nothing (no auth anywhere, fleet rule).

func httpServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	reads, id := realReader(t)
	srv := httptest.NewServer(inboundmcp.Handler(inboundmcp.NewServer(inboundmcp.Deps{Reads: reads})))
	t.Cleanup(srv.Close)
	return srv, id
}

func post(t *testing.T, srv *httptest.Server, body, auth string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(raw)
}

func TestInitializeIssuesNoSessionIDAndNeedsNoAuth(t *testing.T) {
	srv, _ := httpServer(t)
	for _, auth := range []string{"", "Bearer nonsense"} {
		status, header, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`, auth)
		if status != http.StatusOK || header.Get("Mcp-Session-Id") != "" || !strings.Contains(body, "equipment-management-mcp") {
			t.Fatalf("initialize (Authorization %q) = %d session %q body %s", auth, status, header.Get("Mcp-Session-Id"), body)
		}
	}
}

func TestABareToolCallOverHTTPWorksWithoutASessionAndReturnsNoSessionHeader(t *testing.T) {
	srv, _ := httpServer(t)
	status, header, body := post(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, "")
	if status != http.StatusOK || header.Get("Mcp-Session-Id") != "" || !strings.Contains(body, "list_equipment_units") || !strings.Contains(body, "get_checklist_template") {
		t.Fatalf("tools/list = %d session %q %s", status, header.Get("Mcp-Session-Id"), body)
	}
	status, header, body = post(t, srv, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_equipment_unit","arguments":{"site":"WH1","unit_code":"RT-02"}}}`, "")
	if status != http.StatusOK || header.Get("Mcp-Session-Id") != "" || !strings.Contains(body, `\"status\":\"IN_USE\"`) && !strings.Contains(body, `"status":"IN_USE"`) {
		t.Fatalf("tools/call = %d session %q %s", status, header.Get("Mcp-Session-Id"), body)
	}
}

// A real client over real Streamable HTTP: every tool answers, and a refusal is a tool error naming the REST slug.
func TestARealClientOverStreamableHTTP(t *testing.T) {
	srv, id := httpServer(t)
	s, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil).
		Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if got, isErr := call(t, s, "get_equipment_session", map[string]any{"session_id": id}); isErr || got["associate_id"] != "A-1" {
		t.Fatalf("get_equipment_session over HTTP = %v", got)
	}
	if e, isErr := call(t, s, "get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "RT-99"}); !isErr || !strings.HasPrefix(e["error"].(string), "not-found:") {
		t.Fatalf("an unknown unit over HTTP = %v", e)
	}
}
