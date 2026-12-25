---
paths:
  - "internal/adapters/**/kafka/**"
  - "internal/adapters/outbound/events/**"
  - "apis/asyncapi*"
---

# Cross-service integration events (Kafka)

This service **publishes** and consumes nothing: it writes to one topic, `warehouse.equipment-management.events` (the
integration topic), through the transactional outbox (`outbox_events`, migration 0005) and the relay in `cmd/api`. There is
no analytics topic and no consumer (ADR 0011). The decisions are in `docs/adr/0011-cloudevents-events-and-outbox.md`; the
contract is `apis/asyncapi.yaml` (AsyncAPI 3.0.0, linted by `make api-lint`).

- Domain events leave the use cases through `ports.EventSink`; the Postgres adapter is `postgres.OutboxWriter`, which
  encodes every event first and inserts the rows on the transaction in the context. Never write to Kafka from a handler.
- `internal/adapters/outbound/events` is the ONLY place that builds a message, and it builds it through the helper.
  A domain event without an encoder fails a sensor; a new one needs an encoder, a schema and a message in the spec in the
  same change, and a golden file.
- Every unit-scoped event carries `version` and `unit_status`: the unit's version and status AFTER the command. The events of
  one command carry the SAME version (the session events carry the unit's version too: `UnitVersion` on the domain event).
  Key = subject = the unit id; the type code for `EquipmentTypeDefined`.
- The relay (`postgres.OutboxRelay`) claims the unpublished rows with `FOR UPDATE SKIP LOCKED`, at most one row per key per
  pass, sends each with acks from all in-sync replicas, parks a row at the attempt cap or at once for an undeliverable one,
  and every composition root passes the cap explicitly (`TestOutboxRelaysPassAttemptCap`).
- `KAFKA_BROKERS` is required at boot; `/readyz` stays Postgres only (the outbox absorbs a broker outage).

## Events: CloudEvents 1.0 is MANDATORY

Every Kafka message this service produces or consumes (integration
`warehouse.<ctx>.events` AND analytics `warehouse.<ctx>.analytics`) is a
CloudEvents 1.0 event in structured content mode. This is a hard fleet rule,
not a preference — there is nothing to "choose" here:

- No flat envelope (`event_id`/`event_type`/`occurred_at`), no dual-write,
  no dual-read, no envelope toggle env var (`EVENT_ENVELOPE_MODE` is gone
  fleet-wide). `internal/architecture/fitness_test.go`'s
  `TestNoEventEnvelopeToggleOrFlatEnvelope` fails CI on any of them.
- Build/validate/(un)marshal with `github.com/cloudevents/sdk-go/v2/event`
  (latest v2) via ONE helper package,
  internal/adapters/kafka/cloudevents/ — copy it from this template's
  `templates/cloudevents/cloudevents.go.tmpl` (+ its test) and change only
  the per-repo constants. Transport stays `segmentio/kafka-go` (no sdk-go
  protocol/client packages, no hand-rolled CloudEvent structs).
- Every produced message carries the Kafka header
  `content-type: application/cloudevents+json; charset=UTF-8`
  (`cloudevents.ContentTypeHeader()`), next to the W3C trace headers
  (`traceparent`/`tracestate` stay in headers, never duplicated into
  extension attributes). Message key = aggregate id, `kafkago.Hash{}`
  balancer.
- Required attributes: `specversion=1.0`; `id` (UUID v4 minted ONCE per
  domain event and persisted with the outbox row, so redelivery carries
  the same id); `source=/warehouse/<repo>`; `type`; `subject` (aggregate
  instance id, never empty); `time` (domain occurred-at, UTC);
  `datacontenttype=application/json`;
  `dataschema=urn:warehouse:<repo>:<events|analytics>:<EventName>:v<N>`.
  No custom extension attributes without an ADR.
- `type` = `com.warehouse.<subdomain>.<bounded-context>.<entity>.<EventName>`
  (subdomain `wms` or `wes`; this repo's prefix is
  `com.warehouse.wms.equipment-management`). The SAME `type` names the
  occurrence on both the integration and the analytics topic; `dataschema`
  names the payload shape. Breaking payload change => new `.v2` type + new
  dataschema version, never mutate an existing one.
- Consumers decode with `cloudevents.Decode` (validates), dispatch on the
  FULL `type` string (never a short name or suffix match), ignore unknown
  types, read `time`/`subject` from attributes and the payload via
  `DataAs`, dedupe on `id`, and DLQ/skip — WARN log + commit past, never
  crash, never block the partition, never fall back to parsing a legacy
  shape — anything that fails CloudEvents validation.
- Tests: a golden exact-JSON test per published `type` (all attributes +
  the `content-type` header); a legacy-flat-message-rejected test per
  consumer; Kafka integration tests via testcontainers only.

Full standard, subdomain table and the fleet's cross-service type
catalogue: warehouse-docs docs/strategic-design/event-standard-cloudevents.md.
This repo records it, with the outbox, in ADR 0011 (`docs/adr/0011-cloudevents-events-and-outbox.md`).

### Published types

| `type` | topic | `subject` and Kafka key | `dataschema` |
| --- | --- | --- | --- |
| `com.warehouse.wms.equipment-management.equipmenttype.EquipmentTypeDefined` | `warehouse.equipment-management.events` | the type code | `urn:warehouse:equipment-management:events:EquipmentTypeDefined:v1` |
| `com.warehouse.wms.equipment-management.equipmentunit.EquipmentUnitRegistered` | `warehouse.equipment-management.events` | the unit id | `urn:warehouse:equipment-management:events:EquipmentUnitRegistered:v1` |
| `com.warehouse.wms.equipment-management.equipmentunit.EquipmentAvailabilityChanged` | `warehouse.equipment-management.events` | the unit id | `urn:warehouse:equipment-management:events:EquipmentAvailabilityChanged:v1` |
| `com.warehouse.wms.equipment-management.session.EquipmentSignedOn` | `warehouse.equipment-management.events` | the unit id | `urn:warehouse:equipment-management:events:EquipmentSignedOn:v1` |
| `com.warehouse.wms.equipment-management.session.EquipmentSignedOff` | `warehouse.equipment-management.events` | the unit id | `urn:warehouse:equipment-management:events:EquipmentSignedOff:v1` |
| `com.warehouse.wms.equipment-management.inspection.PreUseInspectionRecorded` | `warehouse.equipment-management.events` | the unit id | `urn:warehouse:equipment-management:events:PreUseInspectionRecorded:v1` |

### What a consumer must do

Dedupe by the CloudEvents `id`; keep the highest `version` per `unit_id` (per `type_code` for `EquipmentTypeDefined`) and never
apply events by receive order; treat an equal `version` as a duplicate-safe fact (the events of one command share it). The
text is in the `info.description` of the spec and in ADR 0011.

### Consumed types

None. The licence feed of ADR 0006 is a consumer that ships in its own change; this file lists its types then.

## Consumer group id

This service consumes no Kafka topic, so it has no group id. The change that adds the licence feed consumer states where
its group id comes from: it must be an environment variable, never a literal
(`TestKafkaConsumerGroupNeverHardcodedInline`).
