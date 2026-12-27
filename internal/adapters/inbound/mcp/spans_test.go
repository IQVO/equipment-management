package mcp_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	inboundmcp "github.com/claudioed/equipment-management/internal/adapters/inbound/mcp"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// recordSpans installs a span recorder as the global tracer provider for one test.
func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	return sr
}

func spanAttrs(s sdktrace.ReadOnlySpan) map[attribute.Key]string {
	out := map[attribute.Key]string{}
	for _, kv := range s.Attributes() {
		out[kv.Key] = kv.Value.String()
	}
	return out
}

func spansNamed(sr *tracetest.SpanRecorder, name string) []sdktrace.ReadOnlySpan {
	var out []sdktrace.ReadOnlySpan
	for _, s := range sr.Ended() {
		if s.Name() == name {
			out = append(out, s)
		}
	}
	return out
}

// faultyReads wraps the real reader and fails the reads a test names, the way the store does: with text that holds a
// DSN and a statement, or echoing the raw model input.
type faultyReads struct {
	inboundmcp.Reads
	unit func(site, code string) error
}

const leakyDSN = "postgres://equipment:***@db.internal:5432/equipment"

func (f faultyReads) GetUnit(ctx context.Context, site, code string) (views.UnitView, error) {
	if err := f.unit(site, code); err != nil {
		return views.UnitView{}, err
	}
	return f.Reads.GetUnit(ctx, site, code)
}

func faulty(t *testing.T, fail func(site, code string) error) *sdk.ClientSession {
	t.Helper()
	reads, _ := realReader(t)
	return connect(t, faultyReads{Reads: reads, unit: fail})
}

// Every tool call is ONE "mcp.tool <name>" span carrying gen_ai.operation.name=execute_tool, the tool name and its
// declared authority; a failed call records the MAPPED slug and marks the span Error.
func TestEveryToolCallIsOneSpanWithTheAuthority(t *testing.T) {
	sr := recordSpans(t)
	s, id := session(t)
	calls := map[string]map[string]any{
		"list_equipment_units":           {"site": siteWH1},
		"get_equipment_unit":             {"site": siteWH1, "unit_code": "RT-01"},
		"list_active_equipment_sessions": {"site": siteWH1},
		"get_equipment_session":          {"session_id": id},
		"get_site_equipment_policy":      {"site": siteWH1},
		"get_checklist_template":         {"template_id": "pre-use", "version": 1},
	}
	for name, args := range calls {
		if _, isErr := call(t, s, name, args); isErr {
			t.Fatalf("%s failed", name)
		}
		spans := spansNamed(sr, "mcp.tool "+name)
		if len(spans) != 1 {
			t.Fatalf("%s: spans = %d, want 1", name, len(spans))
		}
		a := spanAttrs(spans[0])
		if a["gen_ai.operation.name"] != "execute_tool" || a["gen_ai.tool.name"] != name || a["warehouse.authority"] != "L1" {
			t.Errorf("%s: attributes = %v", name, a)
		}
		if spans[0].Status().Code != codes.Unset || len(spans[0].Events()) != 0 {
			t.Errorf("%s: the successful call = %+v %v", name, spans[0].Status(), spans[0].Events())
		}
	}
	call(t, s, "get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "RT-99"})
	units := spansNamed(sr, "mcp.tool get_equipment_unit")
	if len(units) != 2 {
		t.Fatalf("get_equipment_unit spans = %d, want 2", len(units))
	}
	if failed := units[1]; failed.Status().Code != codes.Error || failed.Status().Description != "not-found" || len(failed.Events()) != 1 || failed.Events()[0].Name != "exception" {
		t.Errorf("the failed call = %+v %v", failed.Status(), failed.Events())
	}
}

// An unexpected error reaches neither the model nor the trace: the span holds the generic internal-error.
func TestAnInfrastructureErrorLeavesNoDSNInTheSpan(t *testing.T) {
	sr := recordSpans(t)
	s := faulty(t, func(string, string) error {
		return errors.New("dial " + leakyDSN + ": SELECT code FROM equipment_units: connection refused")
	})
	e, isErr := call(t, s, "get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": "RT-01"})
	if !isErr || e["error"] != "internal-error: an unexpected internal error occurred" {
		t.Fatalf("get_equipment_unit = %v", e)
	}
	spans := spansNamed(sr, "mcp.tool get_equipment_unit")
	if len(spans) != 1 || spans[0].Status().Description != "internal-error" {
		t.Fatalf("spans = %v", spans)
	}
	for _, ev := range spans[0].Events() {
		for _, kv := range ev.Attributes {
			if strings.Contains(kv.Value.String(), "postgres://") || strings.Contains(kv.Value.String(), "SELECT") {
				t.Errorf("the span event %s leaks %q", ev.Name, kv.Value.String())
			}
		}
	}
}

// The span carries the slug only. The raw model input a not-found echoes reaches the model's tool result, never the trace.
func TestAFailedCallSpanCarriesTheSlugNotTheRawId(t *testing.T) {
	sr := recordSpans(t)
	raw := "RT-" + strings.Repeat("x", 64)
	s := faulty(t, func(site, code string) error { return fmt.Errorf("unit %s/%s: %w", site, code, ports.ErrNotFound) })
	e, isErr := call(t, s, "get_equipment_unit", map[string]any{"site": siteWH1, "unit_code": raw})
	if msg, _ := e["error"].(string); !isErr || !strings.HasPrefix(msg, "not-found: ") || !strings.Contains(msg, raw) {
		t.Fatalf("get_equipment_unit = %v, want the not-found tool error naming the id", e)
	}
	spans := spansNamed(sr, "mcp.tool get_equipment_unit")
	if len(spans) != 1 || spans[0].Status().Code != codes.Error || spans[0].Status().Description != "not-found" {
		t.Fatalf("spans = %+v", spans)
	}
	for _, ev := range spans[0].Events() {
		for _, kv := range ev.Attributes {
			if strings.Contains(kv.Value.String(), raw) {
				t.Errorf("the span event %s carries the raw id: %s=%q", ev.Name, kv.Key, kv.Value.String())
			}
		}
	}
}

// A call the SDK refuses before any handler still has its span, under a bounded name.
func TestARefusedToolCallIsASpan(t *testing.T) {
	sr := recordSpans(t)
	s, _ := session(t)
	_, _ = s.CallTool(context.Background(), &sdk.CallToolParams{Name: "drop_" + strings.Repeat("x", 64)})
	_, _ = s.CallTool(context.Background(), &sdk.CallToolParams{Name: "get_equipment_unit", Arguments: map[string]any{"site": 1}})
	for _, name := range []string{"mcp.tool unknown", "mcp.tool get_equipment_unit"} {
		spans := spansNamed(sr, name)
		if len(spans) != 1 || spans[0].Status().Code != codes.Error || spans[0].Status().Description != "invalid-request" {
			t.Errorf("%s: spans = %+v", name, spans)
		}
	}
}

var _ = usecases.ErrInvalidQuery // the slugs of the REST catalogue are the use cases'
