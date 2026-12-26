//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestAFailedQuerySpanCarriesTheSQLStateAndNoValue(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	pool := newLeakSafePool(t)

	ctx, parent := provider.Tracer("test").Start(context.Background(), "request")
	var n int
	if err := pool.QueryRow(ctx, "SELECT CAST($1::text AS int)", "secret-value").Scan(&n); err == nil {
		t.Fatal("the cast succeeded")
	}
	parent.End()

	dump, sawState := "", false
	for _, s := range exporter.GetSpans() {
		dump += s.Name + " " + s.Status.Description
		for _, a := range s.Attributes {
			dump += " " + a.Value.String()
			sawState = sawState || a.Value.String() == "22P02"
		}
		for _, e := range s.Events {
			for _, a := range e.Attributes {
				dump += " " + a.Value.String()
			}
		}
	}
	if strings.Contains(dump, "secret-value") || !sawState {
		t.Fatalf("spans = %s", dump)
	}
}
