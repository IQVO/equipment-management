package events_test

import (
	"context"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/domain/shared"
	"github.com/claudioed/equipment-management/internal/testing/capabilitycases"
)

// The capability pattern the event spec publishes accepts and refuses what the domain grammar accepts and refuses, for
// both events that carry grants.
func TestTheAsyncAPICapabilityPatternIsTheDomainGrammar(t *testing.T) {
	spec, s := loadAsyncSpec(t), newScenario(t)
	for _, c := range []struct{ event, schema string }{{"signed_on", "EquipmentSignedOnEvent"}, {"type_defined", "EquipmentTypeDefinedEvent"}} {
		m, err := events.Encoder{}.Encode(context.Background(), s.get(c.event))
		check(t, err)
		valid := validator(t, spec, c.schema)
		for _, grant := range append(capabilitycases.Accepted(), capabilitycases.Refused()...) {
			v := asJSONValue(t, m.Value).(map[string]any)
			v["data"].(map[string]any)["capabilities"] = []any{grant}
			_, domainErr := shared.NewCapability(grant)
			if got := valid(v) == nil; got != (domainErr == nil) {
				t.Errorf("%s: capability %q: the spec accepts it = %v, the domain accepts it = %v", c.event, grant, got, domainErr == nil)
			}
		}
	}
}
