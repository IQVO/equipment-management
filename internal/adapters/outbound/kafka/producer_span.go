package kafka

import (
	"context"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/claudioed/equipment-management/internal/adapters/outbound/kafka"

// headerCarrier reads and writes the W3C trace context in Kafka headers.
type headerCarrier struct{ msg *kafkago.Message }

func (c headerCarrier) Get(key string) string {
	for _, h := range c.msg.Headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func (c headerCarrier) Set(key, value string) {
	for i := range c.msg.Headers {
		if c.msg.Headers[i].Key == key {
			c.msg.Headers[i].Value = []byte(value)
			return
		}
	}
	c.msg.Headers = append(c.msg.Headers, kafkago.Header{Key: key, Value: []byte(value)})
}

func (c headerCarrier) Keys() []string {
	keys := make([]string, len(c.msg.Headers))
	for i, h := range c.msg.Headers {
		keys[i] = h.Key
	}
	return keys
}

// startProducerSpan starts the span of one published message, a child of the trace stored with the outbox row, and
// hands that span on in the message headers. A row stored without a trace is published with its headers unchanged.
func startProducerSpan(ctx context.Context, msg *kafkago.Message) (context.Context, trace.Span) {
	carrier := headerCarrier{msg}
	stored := carrier.Get("traceparent") != ""
	ctx = otel.GetTextMapPropagator().Extract(ctx, carrier)
	ctx, span := otel.Tracer(tracerName).Start(ctx, "publish "+msg.Topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(semconv.MessagingSystemKafka, semconv.MessagingDestinationName(msg.Topic),
			semconv.MessagingOperationTypeSend, semconv.MessagingOperationName("publish")))
	if stored {
		otel.GetTextMapPropagator().Inject(ctx, carrier)
	}
	return ctx, span
}

// tracedError carries the producer span of a failed send, so the relay's log line can name its trace.
type tracedError struct {
	err  error
	span trace.SpanContext
}

func (e tracedError) Error() string                  { return e.err.Error() }
func (e tracedError) Unwrap() error                  { return e.err }
func (e tracedError) SpanContext() trace.SpanContext { return e.span }

// failSpan marks the span failed with a fixed description and attaches the span to err.
func failSpan(span trace.Span, err error) error {
	span.SetStatus(codes.Error, "kafka write failed")
	return tracedError{err: err, span: span.SpanContext()}
}
