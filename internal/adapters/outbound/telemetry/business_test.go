package telemetry_test

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/telemetry"
)

func TestBusinessCountersCarryOutcomeAndReason(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(noop.NewMeterProvider()) })
	b, err := telemetry.NewBusiness()
	if err != nil {
		t.Fatal(err)
	}
	b.SignOn(context.Background(), "rejected", "unit-in-use")
	b.Inspection(context.Background(), "pass", "")
	var got metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &got); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, sm := range got.ScopeMetrics {
		for _, m := range sm.Metrics {
			p := m.Data.(metricdata.Sum[int64]).DataPoints[0]
			o, _ := p.Attributes.Value("outcome")
			r, _ := p.Attributes.Value("reason")
			seen[m.Name] = o.AsString() + "/" + r.AsString()
		}
	}
	if seen["equipment_management.session.signed_on"] != "rejected/unit-in-use" || seen["equipment_management.inspection.recorded"] != "pass/" {
		t.Fatalf("counters = %v", seen)
	}
}
