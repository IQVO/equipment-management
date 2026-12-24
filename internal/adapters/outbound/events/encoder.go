package events

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	kafkago "github.com/segmentio/kafka-go"

	"github.com/claudioed/equipment-management/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// The entity segment of the `type` of an event, lower case with no separator: the type and the unit say what they are,
// a session and an inspection say theirs.
const (
	EntityType       = "equipmenttype"
	EntityUnit       = "equipmentunit"
	EntitySession    = "session"
	EntityInspection = "inspection"
)

// SchemaVersion is the dataschema version of every payload. A breaking change to a payload is a new `.v2` type with its
// own encoder, never a change to a version-1 shape.
const SchemaVersion = 1

// The wire names of the events. The domain names the same events without the Equipment prefix.
const (
	nameTypeDefined  = "EquipmentTypeDefined"
	nameUnit         = "EquipmentUnitRegistered"
	nameAvailability = "EquipmentAvailabilityChanged"
	nameSignedOn     = "EquipmentSignedOn"
	nameSignedOff    = "EquipmentSignedOff"
	nameInspection   = "PreUseInspectionRecorded"
)

// ErrNoEncoder is returned for a domain event this package has no encoder for. A new domain event without an encoder
// fails the unit of work that raised it; the sensor in the tests fails earlier.
var ErrNoEncoder = errors.New("events: no encoder for the domain event")

// ErrNoUnitVersion is returned for a session event that names no unit version: the events are keyed by the unit and
// ordered by its version, so one with none cannot be published.
var ErrNoUnitVersion = errors.New("events: the session event carries no unit version")

// Encoder builds the outbox message of a domain event. The zero value mints ids with a random UUID; a test injects
// NewID.
type Encoder struct {
	// NewID mints the CloudEvents id of one occurrence. Nil means a random UUID (version 4).
	NewID func() string
}

// shape is what an event contributes to the envelope: its entity, name, subject, time and payload.
type shape struct {
	entity  string
	name    string
	subject string
	at      time.Time
	data    any
}

// Encode builds the message of one domain event. The encoding is pure: the trace headers are the only thing it reads
// from ctx.
func (e Encoder) Encode(ctx context.Context, ev ports.Event) (Message, error) {
	s, err := describe(ev)
	if err != nil {
		return Message{}, err
	}
	id := e.mint()
	value, err := cloudevents.New(cloudevents.Spec{
		ID: id, Entity: s.entity, EventName: s.name, Subject: s.subject, Time: s.at,
		Stream: cloudevents.StreamEvents, Version: SchemaVersion, Data: s.data,
	})
	if err != nil {
		return Message{}, fmt.Errorf("events: encode %s: %w", s.name, err)
	}
	ct := cloudevents.ContentTypeHeader()
	headers := append([]Header{{Key: ct.Key, Value: string(ct.Value)}}, traceHeaders(ctx)...)
	return Message{
		Topic: TopicEvents, Key: []byte(s.subject), EventType: cloudevents.Type(s.entity, s.name),
		EventID: id, Value: value, Headers: headers,
	}, nil
}

func (e Encoder) mint() string {
	if e.NewID != nil {
		return e.NewID()
	}
	return uuid.NewString()
}

// EncodeAll encodes the events in order. The first failure aborts: the caller fails its unit of work, so nothing is
// half written.
func (e Encoder) EncodeAll(ctx context.Context, evs ...ports.Event) ([]Message, error) {
	out := make([]Message, 0, len(evs))
	for _, ev := range evs {
		m, err := e.Encode(ctx, ev)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// KafkaHeaders converts the headers of a message to kafka-go's.
func KafkaHeaders(hs []Header) []kafkago.Header {
	out := make([]kafkago.Header, len(hs))
	for i, h := range hs {
		out[i] = kafkago.Header{Key: h.Key, Value: []byte(h.Value)}
	}
	return out
}

// describe maps a domain event to its envelope facts and payload. The domain raises events by value only.
func describe(ev ports.Event) (shape, error) {
	switch v := ev.(type) {
	case equipment.TypeDefined:
		return shape{entity: EntityType, name: nameTypeDefined, subject: v.Code.String(), at: v.OccurredAt, data: typeDefinedData(v)}, nil
	case equipment.UnitRegistered:
		return shape{entity: EntityUnit, name: nameUnit, subject: v.UnitID.String(), at: v.OccurredAt, data: unitRegisteredData(v)}, nil
	case equipment.AvailabilityChanged:
		return shape{entity: EntityUnit, name: nameAvailability, subject: v.UnitID.String(), at: v.OccurredAt, data: availabilityData(v)}, nil
	case session.SignedOn:
		if v.UnitVersion < 1 {
			return shape{}, fmt.Errorf("%w: %s", ErrNoUnitVersion, nameSignedOn)
		}
		return shape{entity: EntitySession, name: nameSignedOn, subject: v.UnitID.String(), at: v.StartedAt, data: signedOnData(v)}, nil
	case session.SignedOff:
		if v.UnitVersion < 1 {
			return shape{}, fmt.Errorf("%w: %s", ErrNoUnitVersion, nameSignedOff)
		}
		return shape{entity: EntitySession, name: nameSignedOff, subject: v.UnitID.String(), at: v.EndedAt, data: signedOffData(v)}, nil
	case inspection.PreUseInspectionRecorded:
		return shape{entity: EntityInspection, name: nameInspection, subject: v.UnitID.String(), at: v.RecordedAt, data: inspectionData(v)}, nil
	}
	return shape{}, fmt.Errorf("%w: %T", ErrNoEncoder, ev)
}

// EncodedDomainNames lists, sorted, the names of the domain events this package encodes. The sensor compares it with
// the events the domain declares.
func EncodedDomainNames() []string {
	names := []string{
		equipment.TypeDefined{}.EventName(), equipment.UnitRegistered{}.EventName(), equipment.AvailabilityChanged{}.EventName(),
		session.SignedOn{}.EventName(), session.SignedOff{}.EventName(), inspection.PreUseInspectionRecorded{}.EventName(),
	}
	sort.Strings(names)
	return names
}

// EncodedEventNames lists, sorted, the wire names of the events this package encodes: the messages the AsyncAPI
// contract declares.
func EncodedEventNames() []string {
	names := []string{nameTypeDefined, nameUnit, nameAvailability, nameSignedOn, nameSignedOff, nameInspection}
	sort.Strings(names)
	return names
}
