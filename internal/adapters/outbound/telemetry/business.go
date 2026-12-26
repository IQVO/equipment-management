package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Business is the OTLP counters behind ports.BusinessMetrics.
type Business struct{ signOns, inspections metric.Int64Counter }

// NewBusiness creates the counters on the global MeterProvider.
func NewBusiness() (*Business, error) {
	meter := otel.Meter("github.com/claudioed/equipment-management")
	signOns, err := meter.Int64Counter("equipment_management.session.signed_on", metric.WithDescription("Sign-on commands by outcome and reason."))
	if err != nil {
		return nil, err
	}
	inspections, err := meter.Int64Counter("equipment_management.inspection.recorded", metric.WithDescription("Pre-use inspection commands by outcome and reason."))
	if err != nil {
		return nil, err
	}
	return &Business{signOns: signOns, inspections: inspections}, nil
}

// SignOn counts one sign-on command.
func (b *Business) SignOn(ctx context.Context, outcome, reason string) {
	b.signOns.Add(ctx, 1, outcomeOf(outcome, reason))
}

// Inspection counts one pre-use inspection command.
func (b *Business) Inspection(ctx context.Context, outcome, reason string) {
	b.inspections.Add(ctx, 1, outcomeOf(outcome, reason))
}

func outcomeOf(outcome, reason string) metric.AddOption {
	return metric.WithAttributes(attribute.String("outcome", outcome), attribute.String("reason", reason))
}
