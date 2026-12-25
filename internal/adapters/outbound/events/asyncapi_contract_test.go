package events_test

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/equipment-management/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
)

// entityOf is written here and not read from the encoder, so a wrong entity in either one fails.
var entityOf = map[string]string{
	"EquipmentTypeDefined": "equipmenttype", "EquipmentUnitRegistered": "equipmentunit", "EquipmentAvailabilityChanged": "equipmentunit",
	"EquipmentSignedOn": "session", "EquipmentSignedOff": "session", "PreUseInspectionRecorded": "inspection",
}

// wireName is the name of the event on the wire: the last segment of its type.
func wireName(m events.Message) string { return m.EventType[strings.LastIndex(m.EventType, ".")+1:] }

// Every event the use cases raise, encoded, is a valid message of the spec: the envelope and `data` satisfy the schema the
// spec publishes for its type.
func TestEncodedEventsSatisfyTheAsyncAPISchemas(t *testing.T) {
	spec, s := loadAsyncSpec(t), newScenario(t)
	if len(s.events) != 12 {
		t.Fatalf("the scenario names %d events, want 12: every kind of the six, with the optional members present and absent", len(s.events))
	}
	for _, n := range s.events {
		m, err := events.Encoder{}.Encode(context.Background(), n.ev)
		check(t, err)
		if err := validator(t, spec, wireName(m)+"Event")(asJSONValue(t, m.Value)); err != nil {
			t.Errorf("%s does not satisfy the spec: %v\n%s", n.name, err, m.Value)
		}
	}
}

// The validator is not vacuous: a payload that loses a required field, carries a wrong constant, a wrong type or a value
// outside an enum is refused.
func TestTheAsyncAPISchemasRefuseABrokenPayload(t *testing.T) {
	spec, s := loadAsyncSpec(t), newScenario(t)
	m, err := events.Encoder{}.Encode(context.Background(), s.get("signed_on"))
	check(t, err)
	valid := validator(t, spec, "EquipmentSignedOnEvent")
	mutate := func(f func(env, data map[string]any)) any {
		v := asJSONValue(t, m.Value).(map[string]any)
		f(v, v["data"].(map[string]any))
		return v
	}
	for name, v := range map[string]any{
		"no unit id":              mutate(func(_, d map[string]any) { delete(d, "unit_id") }),
		"version as text":         mutate(func(_, d map[string]any) { d["version"] = "3" }),
		"version zero":            mutate(func(_, d map[string]any) { d["version"] = 0 }),
		"unknown status":          mutate(func(_, d map[string]any) { d["unit_status"] = "BROKEN" }),
		"bad capability":          mutate(func(_, d map[string]any) { d["capabilities"] = []any{"lift-high"} }),
		"lower-case access class": mutate(func(_, d map[string]any) { d["capabilities"] = []any{"access:lift-high"} }),
		"upper-case hu":           mutate(func(_, d map[string]any) { d["capabilities"] = []any{"access:LIFT_HIGH", "hu:PALLET"} }),
		"no capabilities":         mutate(func(_, d map[string]any) { delete(d, "capabilities") }),
		"foreign type":            mutate(func(e, _ map[string]any) { e["type"] = "com.warehouse.wms.equipment-management.session.Other" }),
		"foreign source":          mutate(func(e, _ map[string]any) { e["source"] = "/warehouse/other" }),
		"version 1.1":             mutate(func(e, _ map[string]any) { e["specversion"] = "1.1" }),
		"no subject":              mutate(func(e, _ map[string]any) { delete(e, "subject") }),
		"foreign schema": mutate(func(e, _ map[string]any) {
			e["dataschema"] = "urn:warehouse:equipment-management:events:EquipmentSignedOn:v2"
		}),
		"session id by hand": mutate(func(_, d map[string]any) { d["session_id"] = "not-a-uuid" }),
	} {
		if err := valid(v); err == nil {
			t.Errorf("%s: the schema accepted a broken payload", name)
		}
	}
	if err := valid(asJSONValue(t, m.Value)); err != nil {
		t.Fatalf("the unbroken payload is refused: %v", err)
	}
}

// The spec lists exactly the events the domain can raise, all on the one integration topic, and each message's constants
// are the ones the CloudEvents helper builds.
func TestAsyncAPIListsExactlyTheEventsTheDomainRaises(t *testing.T) {
	spec := loadAsyncSpec(t)
	if got, want := specMessages(spec), events.EncodedEventNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("spec messages %v, encoded events %v", got, want)
	}
	if got := len(consumedMessages(spec)); got != 0 {
		t.Fatalf("the spec lists %d consumed messages: this service consumes nothing", got)
	}
	own := ownChannels(spec)
	if len(own) != 1 {
		t.Fatalf("channels this service writes = %v, want the one integration topic", own)
	}
	ch := spec.Channels[own[0]]
	if ch.Address != events.TopicEvents {
		t.Fatalf("channel address %q, want %q", ch.Address, events.TopicEvents)
	}
	var onChannel []string
	for name := range ch.Messages {
		onChannel = append(onChannel, name)
	}
	sort.Strings(onChannel)
	if !reflect.DeepEqual(onChannel, events.EncodedEventNames()) {
		t.Fatalf("channel carries %v", onChannel)
	}
	if len(entityOf) != len(events.EncodedEventNames()) {
		t.Fatalf("entityOf names %d events, the encoder %d", len(entityOf), len(events.EncodedEventNames()))
	}
	for _, name := range events.EncodedEventNames() {
		env, ok := spec.Components.Schemas[name+"Event"].(map[string]any)
		if !ok {
			t.Fatalf("no schema %sEvent", name)
		}
		props := env["properties"].(map[string]any)
		for attr, want := range map[string]string{
			"type": cloudevents.Type(entityOf[name], name), "source": cloudevents.Source,
			"dataschema":      cloudevents.DataSchema(cloudevents.StreamEvents, name, events.SchemaVersion),
			"datacontenttype": cloudevents.DataContentType, "specversion": cloudevents.SpecVersion,
		} {
			if got := props[attr].(map[string]any)["const"]; got != want {
				t.Errorf("%s.%s const = %v, the helper builds %q", name, attr, got, want)
			}
		}
	}
}

// Every example of the spec is exactly what the encoder writes for the event it shows (the golden files): the published
// examples cannot drift from the wire.
func TestAsyncAPIExamplesAreTheGoldenEnvelopes(t *testing.T) {
	spec := loadAsyncSpec(t)
	golden := map[string]string{
		"EquipmentTypeDefined/defined": "type_defined", "EquipmentTypeDefined/minimal": "type_defined_minimal",
		"EquipmentUnitRegistered/registered":          "unit_registered",
		"EquipmentAvailabilityChanged/in-use":         "availability_changed_in_use",
		"EquipmentAvailabilityChanged/available":      "availability_changed_available",
		"EquipmentAvailabilityChanged/out-of-service": "availability_changed_out_of_service",
		"EquipmentSignedOn/signed-on":                 "signed_on",
		"EquipmentSignedOn/without-station":           "signed_on_without_station",
		"EquipmentSignedOff/signed-off":               "signed_off",
		"EquipmentSignedOff/unit-out-of-service":      "signed_off_unit_out_of_service",
		"PreUseInspectionRecorded/pass":               "inspection_pass",
		"PreUseInspectionRecorded/fail":               "inspection_fail",
	}
	seen := 0
	for name, msg := range spec.Components.Messages {
		for _, ex := range msg.Examples {
			file, ok := golden[name+"/"+ex.Name]
			if !ok {
				t.Errorf("example %s/%s has no golden file", name, ex.Name)
				continue
			}
			raw, err := os.ReadFile("testdata/" + file + ".golden.json")
			check(t, err)
			want, _ := json.Marshal(asJSONValue(t, raw))
			got, _ := json.Marshal(ex.Payload)
			if string(got) != string(want) {
				t.Errorf("example %s/%s differs from %s\n spec:   %s\n golden: %s", name, ex.Name, file, got, want)
			}
			seen++
		}
	}
	if seen != len(golden) {
		t.Fatalf("checked %d examples, want %d", seen, len(golden))
	}
}

// Every key the encoder emits, in the envelope, in `data` and in the nested limits, is declared in the schemas of the
// spec, and every required key is emitted. A payload struct that gains a field fails here until the spec declares it.
func TestEveryKeyTheEncoderEmitsIsDeclaredInTheSchemas(t *testing.T) {
	spec, s := loadAsyncSpec(t), newScenario(t)
	for _, n := range s.events {
		m, err := events.Encoder{}.Encode(context.Background(), n.ev)
		check(t, err)
		env := asJSONValue(t, m.Value).(map[string]any)
		name := wireName(m)
		assertKeysAgree(t, n.name+" envelope", schemaOf(t, spec, name+"Event"), env)
		data := env["data"].(map[string]any)
		assertKeysAgree(t, n.name+" data", schemaOf(t, spec, name+"Data"), data)
		if lim, ok := data["limits"].(map[string]any); ok {
			schema := "TypeLimits"
			if name == "EquipmentSignedOn" {
				schema = "SessionLimits"
			}
			assertKeysAgree(t, n.name+" limits", schemaOf(t, spec, schema), lim)
		}
	}
}

// Every message of the spec declares the Kafka headers, and the headers of an encoded message (with a trace in the
// context) satisfy that schema; the schema names exactly the headers the encoder can emit and pins the content type to the
// one the CloudEvents helper writes.
func TestTheMessagesDeclareTheKafkaHeadersTheEncoderWrites(t *testing.T) {
	spec := loadAsyncSpec(t)
	if len(specMessages(spec)) != 6 {
		t.Fatalf("messages raised = %d, want 6", len(specMessages(spec)))
	}
	for name, msg := range spec.Components.Messages {
		if msg.Headers["$ref"] != "#/components/schemas/EventHeaders" {
			t.Errorf("message %s declares headers %v, want a reference to EventHeaders", name, msg.Headers)
		}
	}
	hdrSchema := schemaOf(t, spec, "EventHeaders")
	props := hdrSchema["properties"].(map[string]any)
	if got, want := keysOf(props), []string{"content-type", "traceparent", "tracestate"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("declared headers %v, want %v", got, want)
	}
	if c := props["content-type"].(map[string]any)["const"]; c != cloudevents.MediaType {
		t.Fatalf("content-type const = %v, the helper writes %q", c, cloudevents.MediaType)
	}
	if got := stringsOf(t, hdrSchema["required"]); !reflect.DeepEqual(got, []string{"content-type"}) {
		t.Fatalf("required headers = %v: only content-type is always present", got)
	}

	prev := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prev) })
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	state, err := trace.ParseTraceState("vendor=on")
	check(t, err)
	traced := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled, TraceState: state,
	}))
	valid := validator(t, spec, "EventHeaders")
	ev := newScenario(t).get("signed_on")
	for label, ctx := range map[string]context.Context{"with a trace": traced, "without one": context.Background()} {
		m, err := events.Encoder{}.Encode(ctx, ev)
		check(t, err)
		sent := map[string]any{}
		for _, h := range m.Headers {
			sent[h.Key] = h.Value
		}
		if err := valid(sent); err != nil {
			t.Errorf("headers %s do not satisfy the spec: %v (%v)", label, err, sent)
		}
		for _, k := range keysOf(sent) {
			if _, ok := props[k]; !ok {
				t.Errorf("headers %s: %q is sent and not declared", label, k)
			}
		}
	}
	if err := valid(map[string]any{"content-type": "application/json"}); err == nil {
		t.Error("the headers schema accepts another content type")
	}
	if err := valid(map[string]any{"traceparent": "x"}); err == nil {
		t.Error("the headers schema accepts headers without a content type")
	}
}

// The examples of the spec carry distinct event ids: two different events never share one.
func TestAsyncAPIExamplesCarryDistinctEventIds(t *testing.T) {
	spec := loadAsyncSpec(t)
	seen := map[string]string{}
	for name, msg := range spec.Components.Messages {
		for _, ex := range msg.Examples {
			id, _ := ex.Payload["id"].(string)
			if id == "" {
				t.Errorf("example %s/%s has no id", name, ex.Name)
			}
			if other, dup := seen[id]; dup {
				t.Errorf("example %s/%s repeats the event id %s of %s", name, ex.Name, id, other)
			}
			seen[id] = name + "/" + ex.Name
		}
	}
	if len(seen) != 12 {
		t.Fatalf("checked %d example ids, want 12", len(seen))
	}
}

// Every example, read back through the CloudEvents helper's decoder, is a valid CloudEvent whose type is the one its
// message declares.
func TestAsyncAPIExamplesDecodeThroughTheHelper(t *testing.T) {
	spec := loadAsyncSpec(t)
	for name, msg := range spec.Components.Messages {
		for _, ex := range msg.Examples {
			raw, err := json.Marshal(ex.Payload)
			check(t, err)
			e, err := cloudevents.Decode(raw)
			if err != nil {
				t.Errorf("example %s/%s does not decode: %v", name, ex.Name, err)
				continue
			}
			if want := cloudevents.Type(entityOf[name], name); e.Type() != want {
				t.Errorf("example %s/%s has type %s, want %s", name, ex.Name, e.Type(), want)
			}
		}
	}
}
