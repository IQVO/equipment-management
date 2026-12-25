package kafka_test

import (
	"context"
	"errors"
	"testing"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/kafka"
)

type spanWriter struct {
	sent []kafkago.Message
	err  error
}

func (w *spanWriter) WriteMessages(_ context.Context, msgs ...kafkago.Message) error {
	w.sent = append(w.sent, msgs...)
	return w.err
}
func (w *spanWriter) Close() error { return nil }

func recordSpans(t *testing.T) *tracetest.InMemoryExporter {
	t.Helper()
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	return exporter
}

func TestEverySendIsAProducerSpanOfTheStoredTrace(t *testing.T) {
	exporter := recordSpans(t)
	const traceID, parent = "0af7651916cd43dd8448eb211c80319c", "b7ad6b7169203331"
	w := &spanWriter{}
	m := events.Message{Topic: "topic", Headers: []events.Header{{Key: "traceparent", Value: "00-" + traceID + "-" + parent + "-01"}}}
	if err := kafka.NewSinkWithWriter(w).Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	spans := exporter.GetSpans()
	if len(spans) != 1 || spans[0].SpanKind != trace.SpanKindProducer || spans[0].Parent.SpanID().String() != parent {
		t.Fatalf("spans = %v", spans)
	}
	want := "00-" + traceID + "-" + spans[0].SpanContext.SpanID().String() + "-01"
	if h := w.sent[0].Headers; len(h) != 1 || string(h[0].Value) != want {
		t.Fatalf("headers = %v, want traceparent %s", h, want)
	}
}

func TestAnUntracedRowKeepsItsHeadersAndAFailureMarksTheSpan(t *testing.T) {
	exporter := recordSpans(t)
	cause := errors.New("broker away")
	w := &spanWriter{err: cause}
	err := kafka.NewSinkWithWriter(w).Send(context.Background(), events.Message{Topic: "topic"})
	var traced interface{ SpanContext() trace.SpanContext }
	if !errors.Is(err, cause) || !errors.As(err, &traced) {
		t.Fatalf("err = %v", err)
	}
	spans := exporter.GetSpans()
	if len(w.sent[0].Headers) != 0 || len(spans) != 1 || spans[0].Status.Code != codes.Error || !spans[0].SpanContext.Equal(traced.SpanContext()) {
		t.Fatalf("headers = %v, spans = %v", w.sent[0].Headers, spans)
	}
}
