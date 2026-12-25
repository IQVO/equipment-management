package events_test

import (
	"context"
	"errors"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// goldenIDs are the event ids of the golden envelopes: one per file, so the published examples (which equal the
// goldens) never show two different events with one id.
var goldenIDs = map[string]string{
	"type_defined":                        "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e01",
	"type_defined_minimal":                "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e02",
	"unit_registered":                     "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e03",
	"availability_changed_in_use":         "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e04",
	"availability_changed_available":      "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e05",
	"availability_changed_out_of_service": "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e06",
	"signed_on":                           "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e07",
	"signed_on_without_station":           "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e08",
	"signed_off":                          "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e09",
	"signed_off_unit_out_of_service":      "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e0a",
	"inspection_pass":                     "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e0b",
	"inspection_fail":                     "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5e0c",
}

const fixedEventID = "9f7c2a1e-4b3d-4c5a-8e6f-1a2b3c4d5eff"

func encoderWithID(id string) events.Encoder {
	return events.Encoder{NewID: func() string { return id }}
}

// golden compares got with testdata/<name>.golden.json (or rewrites it under -update).
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden.json")
	got = append(append([]byte{}, got...), '\n')
	if *update {
		check(t, os.WriteFile(path, got, 0o600))
	}
	want, err := os.ReadFile(path)
	check(t, err)
	if string(want) != string(got) {
		t.Fatalf("%s differs from its golden file\n got: %s\nwant: %s", name, got, want)
	}
}

// wire is what each golden event must say about its message, written here and never read from the encoder: the full
// type, the Kafka key (which is the subject) and the topic.
var wire = map[string]struct{ typ, key string }{
	"type_defined":         {"com.warehouse.wms.equipment-management.equipmenttype.EquipmentTypeDefined", "reach-truck"},
	"type_defined_minimal": {"com.warehouse.wms.equipment-management.equipmenttype.EquipmentTypeDefined", "scanner"},
	"unit_registered":      {"com.warehouse.wms.equipment-management.equipmentunit.EquipmentUnitRegistered", string(memory.SeqUnitID(1))},
	"availability_changed_in_use": {
		"com.warehouse.wms.equipment-management.equipmentunit.EquipmentAvailabilityChanged", string(memory.SeqUnitID(1)),
	},
	"availability_changed_available": {
		"com.warehouse.wms.equipment-management.equipmentunit.EquipmentAvailabilityChanged", string(memory.SeqUnitID(1)),
	},
	"availability_changed_out_of_service": {
		"com.warehouse.wms.equipment-management.equipmentunit.EquipmentAvailabilityChanged", string(memory.SeqUnitID(1)),
	},
	"signed_on":                      {"com.warehouse.wms.equipment-management.session.EquipmentSignedOn", string(memory.SeqUnitID(1))},
	"signed_on_without_station":      {"com.warehouse.wms.equipment-management.session.EquipmentSignedOn", string(memory.SeqUnitID(1))},
	"signed_off":                     {"com.warehouse.wms.equipment-management.session.EquipmentSignedOff", string(memory.SeqUnitID(1))},
	"signed_off_unit_out_of_service": {"com.warehouse.wms.equipment-management.session.EquipmentSignedOff", string(memory.SeqUnitID(1))},
	"inspection_pass":                {"com.warehouse.wms.equipment-management.inspection.PreUseInspectionRecorded", string(memory.SeqUnitID(1))},
	"inspection_fail":                {"com.warehouse.wms.equipment-management.inspection.PreUseInspectionRecorded", string(memory.SeqUnitID(2))},
}

// Every kind of event, raised by the real use cases and encoded, is its golden envelope: the topic, the key and the
// subject, the type, the attributes and the data of each, and the content type header (and nothing else: no trace).
func TestEnvelopeGoldenFiles(t *testing.T) {
	s := newScenario(t)
	for _, n := range s.events {
		t.Run(n.name, func(t *testing.T) {
			m, err := encoderWithID(goldenIDs[n.name]).Encode(context.Background(), n.ev)
			check(t, err)
			golden(t, n.name, m.Value)
			w := wire[n.name]
			if m.Topic != "warehouse.equipment-management.events" || string(m.Key) != w.key || m.EventID != goldenIDs[n.name] || m.EventType != w.typ {
				t.Fatalf("topic %q key %q id %q type %q", m.Topic, m.Key, m.EventID, m.EventType)
			}
			want := []events.Header{{Key: "content-type", Value: "application/cloudevents+json; charset=UTF-8"}}
			if !reflect.DeepEqual(m.Headers, want) {
				t.Fatalf("headers = %+v, want only the content type", m.Headers)
			}
		})
	}
	if len(s.events) != len(goldenIDs) || len(wire) != len(goldenIDs) {
		t.Fatalf("the scenario raised %d named events, the tables hold %d and %d", len(s.events), len(goldenIDs), len(wire))
	}
}

// domainEventNames reads the domain packages from disk and returns the types that declare EventName: an event added to
// any domain package, now or later, fails the sensors below until it has an encoder and a message in the contract.
func domainEventNames(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..", "..", "domain")
	entries, err := os.ReadDir(root)
	check(t, err)
	var pkgs, names []string
	for _, e := range entries {
		if e.IsDir() {
			pkgs = append(pkgs, e.Name())
		}
	}
	// The directories are named, not counted: a lost directory fails, and so does a new one, whose events then need
	// an encoder (encoder.go), an AsyncAPI message and the count in TestEveryDomainEventHasAnEncoder.
	if want := []string{"equipment", "inspection", "licence", "policy", "session", "shared"}; !reflect.DeepEqual(pkgs, want) {
		t.Fatalf("the domain packages read from disk are %v, want %v: a new aggregate package needs its events encoded and named here", pkgs, want)
	}
	for _, pkg := range pkgs {
		files, err := os.ReadDir(filepath.Join(root, pkg))
		check(t, err)
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, pkg, f.Name()), nil, 0)
			check(t, err)
			for _, d := range parsed.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv != nil && fn.Name.Name == "EventName" {
					names = append(names, receiverName(fn.Recv.List[0].Type))
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

func receiverName(e ast.Expr) string {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	return e.(*ast.Ident).Name
}

// Every event the domain declares has an encoder, and every encoder is for a declared event. The domain names carry no
// Equipment prefix; the wire names do, and the encoder is the one place that adds it.
func TestEveryDomainEventHasAnEncoder(t *testing.T) {
	declared := domainEventNames(t)
	if len(declared) != 6 {
		t.Fatalf("found %v, the test pins 6 events: a new event needs an encoder (encoder.go), an AsyncAPI message and this count", declared)
	}
	if got := events.EncodedDomainNames(); !reflect.DeepEqual(got, declared) {
		t.Fatalf("encoders for %v, domain declares %v", got, declared)
	}
	wireNames := map[string]string{
		"TypeDefined": "EquipmentTypeDefined", "UnitRegistered": "EquipmentUnitRegistered", "AvailabilityChanged": "EquipmentAvailabilityChanged",
		"SignedOn": "EquipmentSignedOn", "SignedOff": "EquipmentSignedOff", "PreUseInspectionRecorded": "PreUseInspectionRecorded",
	}
	var want []string
	for _, d := range declared {
		want = append(want, wireNames[d])
	}
	sort.Strings(want)
	if got := events.EncodedEventNames(); !reflect.DeepEqual(got, want) {
		t.Fatalf("wire names %v, want %v", got, want)
	}
}

// The sensor of the use cases: every event a use case hands to the sink, whichever command raised it, has an encoder
// and encodes. The scenario runs a command of each kind; the names it saw are the whole catalogue.
func TestEveryEventTheUseCasesRaiseEncodes(t *testing.T) {
	s := newScenario(t)
	seen := map[string]bool{}
	for _, evs := range s.commands {
		msgs, err := events.Encoder{}.EncodeAll(context.Background(), evs...)
		check(t, err)
		if len(msgs) != len(evs) {
			t.Fatalf("encoded %d messages for %d events", len(msgs), len(evs))
		}
		for _, ev := range evs {
			seen[ev.EventName()] = true
		}
	}
	var got []string
	for n := range seen {
		got = append(got, n)
	}
	sort.Strings(got)
	if want := domainEventNames(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("the scenario raised %v, the domain declares %v: the scenario must raise every kind", got, want)
	}
}

type alienEvent struct{}

func (alienEvent) EventName() string { return "Alien" }

func TestAnEventWithoutAnEncoderIsRefused(t *testing.T) {
	_, err := events.Encoder{}.Encode(context.Background(), alienEvent{})
	if !errors.Is(err, events.ErrNoEncoder) {
		t.Fatalf("Encode(alien) = %v, want ErrNoEncoder", err)
	}
	good := newScenario(t).get("unit_registered")
	out, err := events.Encoder{}.EncodeAll(context.Background(), good, alienEvent{}, good)
	if !errors.Is(err, events.ErrNoEncoder) || out != nil {
		t.Fatalf("EncodeAll = %v, %v: one event without an encoder must fail the whole call", out, err)
	}
}

// An event with no subject cannot be published: the envelope refuses it and nothing is returned, so the unit of work
// that raised it fails instead of dropping the message.
func TestAnInvalidEventFailsLoudly(t *testing.T) {
	for name, ev := range map[string]ports.Event{
		"type": equipment.TypeDefined{}, "registered": equipment.UnitRegistered{}, "availability": equipment.AvailabilityChanged{},
		"signed on": session.SignedOn{}, "signed off": session.SignedOff{}, "inspection": inspection.PreUseInspectionRecorded{},
	} {
		if _, err := (events.Encoder{}).Encode(context.Background(), ev); err == nil || errors.Is(err, events.ErrNoEncoder) {
			t.Fatalf("Encode(empty %s event) = %v, want an encoding error", name, err)
		}
	}
}

// A session event is keyed by the unit, so its version is the unit's. An event that names no unit version (the end of a
// session that touched no unit) is refused: publishing the session's own version would order nothing, and a consumer
// that keeps the highest version per unit would drop the fact.
func TestASessionEventWithoutTheUnitVersionIsRefused(t *testing.T) {
	s := newScenario(t)
	on, off := s.get("signed_on").(session.SignedOn), s.get("signed_off").(session.SignedOff)
	on.UnitVersion, off.UnitVersion = 0, 0
	for name, ev := range map[string]ports.Event{"signed on": on, "signed off": off} {
		if _, err := (events.Encoder{}).Encode(context.Background(), ev); !errors.Is(err, events.ErrNoUnitVersion) {
			t.Errorf("Encode(%s without a unit version) = %v, want ErrNoUnitVersion", name, err)
		}
	}
}

// The default id is a random version 4 UUID, minted once for each message.
func TestDefaultIDsAreDistinctVersion4UUIDs(t *testing.T) {
	s := newScenario(t)
	msgs, err := events.Encoder{}.EncodeAll(context.Background(), s.get("signed_on"), s.get("availability_changed_in_use"))
	check(t, err)
	if msgs[0].EventID == msgs[1].EventID || len(msgs[0].EventID) != 36 || msgs[0].EventID[14] != '4' {
		t.Fatalf("default ids %q %q: want two distinct version 4 UUIDs", msgs[0].EventID, msgs[1].EventID)
	}
}

func TestTraceContextIsCapturedAtEncodingTime(t *testing.T) {
	prev := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prev) })
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	state, err := trace.ParseTraceState("vendor=on")
	check(t, err)
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled, TraceState: state,
	}))
	m, err := encoderWithID(fixedEventID).Encode(ctx, newScenario(t).get("signed_on"))
	check(t, err)
	got := map[string]string{}
	for _, h := range m.Headers {
		got[h.Key] = h.Value
	}
	if got["traceparent"] != "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01" || got["tracestate"] != "vendor=on" {
		t.Fatalf("headers = %v", got)
	}
	if len(m.Headers) != 3 || m.Headers[0].Key != "content-type" {
		t.Fatalf("headers = %+v: want the content type first, then traceparent and tracestate", m.Headers)
	}
}

func TestKafkaHeadersKeepKeysAndValues(t *testing.T) {
	got := events.KafkaHeaders([]events.Header{{Key: "a", Value: "1"}, {Key: "b", Value: "2"}})
	if len(got) != 2 || got[0].Key != "a" || string(got[0].Value) != "1" || got[1].Key != "b" || string(got[1].Value) != "2" {
		t.Fatalf("headers = %+v", got)
	}
}

// Instants leave in UTC whatever zone the event holds them in: a consumer reads one form.
func TestEveryInstantIsWrittenInUTC(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	at := time.Date(2026, 12, 23, 13, 0, 0, 123456000, zone) // 10:00:00.123456 UTC
	unit := memory.SeqUnitID(1)
	for name, ev := range map[string]ports.Event{
		"type":       equipment.TypeDefined{Code: "reach-truck", Name: "x", Class: equipment.ClassDevice, Version: 1, OccurredAt: at},
		"registered": equipment.UnitRegistered{UnitID: unit, Site: site, UnitCode: truck, TypeCode: "reach-truck", Status: equipment.StatusAvailable, Version: 1, OccurredAt: at},
		"signed on":  session.SignedOn{SessionID: memory.SeqSessionID(1), UnitID: unit, Site: site, UnitCode: truck, TypeCode: "reach-truck", AssociateID: "A-1", StartedAt: at, UnitStatus: equipment.StatusInUse, Version: 1, UnitVersion: 2},
		"signed off": session.SignedOff{SessionID: memory.SeqSessionID(1), UnitID: unit, Site: site, UnitCode: truck, TypeCode: "reach-truck", AssociateID: "A-1", EndedAt: at, Reason: session.ReasonOperator, UnitStatus: equipment.StatusAvailable, Version: 2, UnitVersion: 3},
		"inspection": inspection.PreUseInspectionRecorded{
			InspectionID: memory.SeqInspectionID(1), UnitID: unit, Site: site, UnitCode: truck, TypeCode: "reach-truck", TemplateID: "t", TemplateVersion: 1,
			Associate: "A-1", Result: inspection.ResultPass, RecordedAt: at, ValidUntil: at.Add(8 * time.Hour), UnitStatus: equipment.StatusAvailable, Version: 2,
		},
	} {
		m, err := encoderWithID(fixedEventID).Encode(context.Background(), ev)
		check(t, err)
		text := string(m.Value)
		if !strings.Contains(text, "2026-12-23T10:00:00.123456Z") || strings.Contains(text, "+03:00") {
			t.Errorf("%s: an instant is not in UTC: %s", name, text)
		}
	}
}
