package telemetry_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/telemetry"
)

func scrape(t *testing.T, m *telemetry.Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, _ := io.ReadAll(rec.Body)
	return string(body)
}

func TestThePurgedRowsCounterAddsEveryBatch(t *testing.T) {
	m, err := telemetry.NewMetrics()
	if err != nil {
		t.Fatal(err)
	}
	if got := scrape(t, m); !strings.Contains(got, "equipment_management_idempotency_purged_rows_total 0\n") {
		t.Fatalf("the counter is not exposed at zero:\n%.400s", got)
	}
	m.IdempotencyPurged(500)
	m.IdempotencyPurged(7)
	if got := scrape(t, m); !strings.Contains(got, "equipment_management_idempotency_purged_rows_total 507\n") {
		t.Fatalf("the counter does not hold 507:\n%s", got)
	}
}

func TestRequestsAreCountedByRoutePatternAndStatus(t *testing.T) {
	m, err := telemetry.NewMetrics()
	if err != nil {
		t.Fatal(err)
	}
	m.ObserveHTTP("GET", "/equipment-types/{code}", 404, 20*time.Millisecond)
	m.ObserveHTTP("GET", "/equipment-types/{code}", 404, 30*time.Millisecond)
	got := scrape(t, m)
	if !strings.Contains(got, `equipment_management_http_requests_total{method="GET",route="/equipment-types/{code}",status="404"} 2`) {
		t.Fatalf("request counter:\n%s", got)
	}
	if !strings.Contains(got, `equipment_management_http_request_duration_seconds_count{method="GET",route="/equipment-types/{code}"} 2`) {
		t.Fatalf("duration histogram:\n%s", got)
	}
}

// A log line written with a context that holds a valid span carries its ids; a line without one does not.
func TestLogLinesCarryTheActiveSpansIDs(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(telemetry.WithTraceContext(slog.NewJSONHandler(&buf, nil)))
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}, TraceFlags: trace.FlagsSampled,
	})
	logger.InfoContext(trace.ContextWithSpanContext(context.Background(), sc), "with a span")
	logger.Info("without one")
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"trace_id":"`+sc.TraceID().String()+`"`) || !strings.Contains(lines[0], `"span_id":"`+sc.SpanID().String()+`"`) {
		t.Fatalf("the line written under a span has no ids: %v", lines)
	}
	if strings.Contains(lines[1], "trace_id") {
		t.Fatalf("a line written without a span has ids: %s", lines[1])
	}
	buf.Reset()
	logger.With("k", "v").WithGroup("g").InfoContext(trace.ContextWithSpanContext(context.Background(), sc), "grouped")
	if got := buf.String(); !strings.Contains(got, `"k":"v"`) || !strings.Contains(got, `"g":{`) || !strings.Contains(got, "trace_id") {
		t.Fatalf("a derived logger lost the attribute, the group or the correlation:\n%s", got)
	}
}

// Setup never blocks on a Collector that is not there and shuts down cleanly.
func TestSetupDoesNotNeedACollector(t *testing.T) {
	stop, err := telemetry.Setup(context.Background(), "equipment-management-test", "test", "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = stop(ctx) // the flush to a missing Collector may report it; what matters is that it returns
}

func TestTheSweepCountersAddWhatEachPassDidAndTheGaugeHoldsTheLastCount(t *testing.T) {
	m, err := telemetry.NewMetrics()
	if err != nil {
		t.Fatal(err)
	}
	got := scrape(t, m)
	for _, want := range []string{
		"equipment_management_session_sweep_ended_total 0\n", "equipment_management_session_sweep_failed_total 0\n", "equipment_management_sessions_active 0\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q is not exposed at zero:\n%.600s", want, got)
		}
	}
	m.SessionsSwept(3, 0)
	m.SessionsSwept(2, 1)
	m.ActiveSessions(9)
	m.ActiveSessions(4)
	got = scrape(t, m)
	for _, want := range []string{
		"equipment_management_session_sweep_ended_total 5\n", "equipment_management_session_sweep_failed_total 1\n", "equipment_management_sessions_active 4\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q is missing:\n%s", want, got)
		}
	}
}
