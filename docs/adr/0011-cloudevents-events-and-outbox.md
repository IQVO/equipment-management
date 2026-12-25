# ADR 0011: CloudEvents 1.0 as the event envelope, the transactional outbox and the Kafka relay

## Status

Accepted (2026-12-24). It replaces the placeholder sink that dropped every event ([ADR 0009](./0009-rest-surface.md),
decision 9) and moves the six events of the catalogue of [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md)
from promised to built.

## Context

[ADR 0007](./0007-application-layer-and-ports.md) gave the use cases an `EventSink` port and [ADR 0008](./0008-postgres-persistence.md)
left the adapter that writes the events to a later change; the binary of [ADR 0009](./0009-rest-surface.md) wired a sink
that dropped them. The commands already raise the facts the other contexts need: a type was defined, a unit was
registered, a unit's availability changed, an associate signed on or off, an inspection was recorded. This change
publishes them. The fleet rules apply: CloudEvents 1.0 in structured mode on every Kafka message, events only through a
transactional outbox, at-least-once delivery with consumers that dedupe on the event id, and no write to Kafka from a
handler. The outbox does not change the lock order of [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md):
the outbox rows are written last, inside the transaction that already holds the licence copy, the unit and the session
locks, and nothing takes a lock after them.

## Decision

### Events and topic

1. **Six types, one topic.** The events of ADR 0006 decision 9 go to `warehouse.equipment-management.events`. The type is
   `com.warehouse.wms.equipment-management.<entity>.<EventName>`:

   | Type | Raised when | Key and subject |
   |---|---|---|
   | `com.warehouse.wms.equipment-management.equipmenttype.EquipmentTypeDefined` | a type is defined, and again after every change of its definition | the type code |
   | `com.warehouse.wms.equipment-management.equipmentunit.EquipmentUnitRegistered` | a unit is registered | the unit id |
   | `com.warehouse.wms.equipment-management.equipmentunit.EquipmentAvailabilityChanged` | the status of a unit changes | the unit id |
   | `com.warehouse.wms.equipment-management.session.EquipmentSignedOn` | a session starts | the unit id |
   | `com.warehouse.wms.equipment-management.session.EquipmentSignedOff` | a session ends, whatever the reason | the unit id |
   | `com.warehouse.wms.equipment-management.inspection.PreUseInspectionRecorded` | an inspection is recorded, pass or fail | the unit id |

   The domain values are named without the `Equipment` prefix the wire names carry (`TypeDefined`, `UnitRegistered`,
   `AvailabilityChanged`, `SignedOn`, `SignedOff`); the encoder adds the prefix and nothing else maps them.
2. **No analytics twin.** The context publishes no `warehouse.equipment-management.analytics` topic and runs no projector.
   The reason is ADR 0001 decision 7: utilisation and downtime can be computed from the session and availability events
   by whoever owns the measurement, and a second topic with a projector would add a pod with no consumer. **The way
   back:** a measurement that cannot be derived from these events earns its own analytics event type, with its own
   dataschema, in a change that also names the consumer; the same outbox carries it to a second topic by adding a topic
   column value, and the projector is then a separate decision of its own. Nothing in this change closes that door.
3. **What raises no event.** A checklist template, a site policy and a licence copy raise none, and nor does a command that
   changes nothing: a replay under its key, a definition that leaves the type as it was.
4. **Payloads (`data`).** Snake case, optional members omitted when absent (never `null`), every instant RFC 3339 in
   UTC, no person data: an associate and a station are opaque ids and a reason is a code.
   - `EquipmentTypeDefined`: the full current definition (`type_code`, `name`, `class`, `capabilities`,
     `requires_pre_use_check`, and when set `licence_qualification`, the pinned checklist, `limits`) and `version`. The lift
     height is in metres, as on the REST surface.
   - `EquipmentUnitRegistered`: `unit_id`, `site`, `unit_code`, `type_code`, `status`, `version`.
   - `EquipmentAvailabilityChanged`: the same identity, `status`, `previous_status`, `reason_code` when the unit goes out
     of service, `version`.
   - `EquipmentSignedOn`: the session and unit ids, `site`, `unit_code`, `type_code`, `associate_id`, `station_id` when
     given, the `capabilities` and `limits` the unit held at that moment (a snapshot), `started_at`, whether the licence
     and the inspection were checked (`licence_checked`, `inspection_checked`), `unit_status`, `version`.
   - `EquipmentSignedOff`: the same identity, `ended_at`, `reason_code`, `unit_status`, `version`.
   - `PreUseInspectionRecorded`: the inspection and unit ids, the checklist and its version, `associate_id`, `result`,
     the failed item codes on a FAIL, `valid_until` on a PASS, `unit_status`, `version`. Answers and remarks stay in the
     service.
5. **One message per event; key and subject are the unit id.** The Kafka key and the CloudEvents `subject` are the unit id
   for every unit, session and inspection event, hashed by the hash balancer, so everything that happens to one unit stays
   ordered on one partition. A type event is keyed by the type code. The key is a partition key, not a reference to parse.
6. **The ordering contract.** Every unit-scoped event carries the **version of the unit and its status after the
   command**. The events of one command carry the SAME `version`: a sign-on raises `EquipmentSignedOn` and then
   `EquipmentAvailabilityChanged` (IN_USE), a sign-off raises `EquipmentSignedOff` and then the change back to AVAILABLE,
   a defect report or taking a unit out of service while it is in use raises `EquipmentSignedOff` (`UNIT_OUT_OF_SERVICE`)
   and then the change to OUT_OF_SERVICE. A failed inspection raises `PreUseInspectionRecorded` and the change to
   OUT_OF_SERVICE; a pass that leaves an available unit available moves the unit's version and raises only
   `PreUseInspectionRecorded`, since no status changed (ADR 0002 decision 14). **The session events carry the unit's
   version, not the session's**: the session's own version (1 while active, 2 once ended) stays inside the aggregate, and
   the domain events `SignedOn` and `SignedOff` gain a `UnitVersion` field, set by the code that has the unit in hand. A
   session event with no unit version (a session ended without touching its unit) is refused by the encoder
   (`ErrNoUnitVersion`) rather than published with a number that orders nothing. A site with no policy publishes exactly
   the two events of a sign-on, with `licence_checked` and `inspection_checked` false, and nothing else.
   Every way a person's use of a unit ends publishes `EquipmentSignedOff`: the operator's sign-off, a supervisor's, the
   cap of the session, a licence revoked or expired, a defect report and taking the unit out of service.

### Envelope

7. **Only through the generated helper.** `internal/adapters/kafka/cloudevents` is generated from the fleet template with
   this repository's constants; `internal/adapters/outbound/events` builds every message through it and every decoder in a
   test goes through it. `id` is a UUID version 4 minted once when the event is encoded and stored with the outbox row, so
   a relay retry republishes the same `id`. `dataschema` is `urn:warehouse:equipment-management:events:<EventName>:v1`. A
   breaking payload change is a new `.v2` type with its own dataschema, never a change of a version 1 shape.
8. **Headers.** Every message carries `content-type: application/cloudevents+json; charset=UTF-8` and the W3C
   `traceparent` (and `tracestate`) of the request that raised the event, read from the context when the event is
   encoded, so a consumer's span parents onto the request and not onto the relay.

### The outbox

9. **Same transaction as the write.** `postgres.OutboxWriter` implements `ports.EventSink`. It encodes every event
   first, then inserts into `outbox_events` on the transaction the context carries, so the rows commit or roll back with
   the aggregates and with the idempotency answer of the same unit of work. A request that loses an idempotency race is
   rolled back whole, outbox rows included. An event that cannot be encoded (a type without an encoder, a session event
   with no unit version) fails the unit with nothing written: loud, never a skipped message. Called with no transaction, a
   batch is written in one transaction of its own. A rollback and a panic leave no row.
10. **Table (migration 0005).** `outbox_events`: `id` (bigserial, the publication order), `event_id`, `topic`,
    `event_type`, `key`, `value` (the full structured-mode envelope), `headers` (a JSON list of key and value),
    `created_at`, `published_at` (null while unpublished), `attempts`, `last_error`. Partial indexes cover the unpublished
    rows by id, the unpublished rows by `(key, id)` and the published rows by age. The name is the fleet's.
11. **The twin.** The in-memory store keeps the domain events as handed over; the encoder is tested on them with golden
    envelopes, and the godog scenarios run the same events through the twin and through the real writer on Postgres.

### The relay

12. **A loop in `cmd/api`, one pod.** `postgres.OutboxRelay` claims at most `OUTBOX_BATCH_SIZE` unpublished rows in id
    order with `FOR UPDATE SKIP LOCKED` and publishes each to Kafka. Two instances would claim disjoint rows, but the
    service runs one pod.
13. **Order per key.** A row is claimable only while no earlier unpublished row of the same key exists (one that has not
    reached the attempt cap). A pass therefore publishes at most one row per key. Two preconditions make this correct,
    and both are the design's, not the database's: (1) **id order equals commit order per key** because every writer of a
    unit locks the unit row before it appends an event (the order of ADR 0004), and every writer of a type locks the type
    row, so two writers of one key are serialised before their outbox inserts; a future writer that appends an event for a
    unit without locking it must not exist. (2) A parked row (decision 15) no longer holds back the later rows of its key.
    A command raises few events per unit (a sign-on is two) and the units of a site are many keys, so the gate costs
    nothing measurable; a test puts five thousand events on distinct keys through the relay and counts the passes.
14. **A row is marked published only after its send returned.** A failed send records the error and the attempt on its
    row, commits the rows sent before it and stops the pass; the relay then waits with backoff from `OUTBOX_RELAY_INTERVAL`
    (500 ms by default) up to 30 seconds. Stopping at the first failure keeps a broker that is away from costing the
    15 second send deadline once per row.
    - **Crash bound.** A crash between a send and its mark republishes the row with the same id. The claim transaction
      spans the sends, so a crash repeats **up to `OUTBOX_BATCH_SIZE` messages**, each with the id of its first copy. A
      test kills a relay after some of its sends and counts the duplicates and the ids.
    - **A refusal is not a transient failure.** The sink marks the answers that concern the message itself (message size
      too large, invalid message, invalid message size, record list too large, a message with no topic) as
      `events.ErrUndeliverable`. With a cap, the relay records the error, **puts the attempts at the cap at once**, logs it
      once at ERROR and carries on with the other keys of the pass. Without a cap there is nothing to park at and a
      refusal is retried like any failure.
15. **The attempt cap.** After `OUTBOX_MAX_ATTEMPTS` failed sends (20 by default, `0` unlimited), or at once for an
    undeliverable row, a row is **parked**: no longer claimed, logged once at ERROR with its id, topic, type and key, and
    kept with its `last_error`. The price:
    - **Overtaking is safe only for a consumer that guards by version** (decision 22). A consumer that applies events in
      receive order would be corrupted by it.
    - **A re-armed row can arrive after newer ones.** An operator who re-arms a parked row publishes an old event after
      the events that overtook it; the same version guard makes that harmless.
    - **The operator sees it.** `equipment_management_outbox_parked` counts the unpublished rows at or past the cap (zero
      when the cap is off). To list them:
      `SELECT id, event_type, key, attempts, last_error, created_at FROM outbox_events WHERE published_at IS NULL AND attempts >= <cap> ORDER BY id;`
      To re-arm one after fixing the cause: `UPDATE outbox_events SET attempts = 0 WHERE id = <id>;`.
16. **The producer.** kafka-go, acknowledged by all in-sync replicas (a fitness test pins it), synchronous, the hash
    balancer on the key, a 10 millisecond batch timeout (the relay sends one row per call, and the library default of one
    second would cap it at about one event a second), two attempts per call, and a 15 second deadline per send because the
    library's dial and lookup carry none. kafka-go has no idempotent producer; a duplicate caused by a retry is the same
    at-least-once case as a crash and carries the same id. The topic is **pre-created** with the infrastructure, before
    the first sync: a group consumer that starts before its topic exists is never assigned its partitions. The service
    never creates a topic; the integration tests create it explicitly.
17. **Shutdown order.** Readiness goes first, then the HTTP drain, then the loops (the relay finishes the send in flight and
    marks its row before it returns, the purge loop and the session sweep finish their pass), then the pool closes, and the
    Kafka writer closes last, after the relay that used it has stopped.
18. **Boot.** `KAFKA_BROKERS` is required: a missing value is a boot error naming it, before the listener binds. The other
    variables are `OUTBOX_RELAY_INTERVAL` (default `500ms`), `OUTBOX_BATCH_SIZE` (100), `OUTBOX_MAX_ATTEMPTS` (20) and
    `OUTBOX_RETENTION` (`168h`). No sibling reads SASL or TLS variables here, so none is added.
19. **`/readyz` stays Postgres only.** The outbox absorbs a broker outage; taking the API out of service because Kafka is
    away would turn a delay in publishing into an outage of the floor. The signal for a stuck relay is the metrics:
    `equipment_management_outbox_pending`, `equipment_management_outbox_parked` and
    `equipment_management_outbox_oldest_unpublished_age_seconds` (read from the database at every scrape, with a deadline
    so a hung read leaves them out instead of hanging the scrape), the counters `equipment_management_outbox_published_total`,
    `equipment_management_outbox_failed_total` and `equipment_management_outbox_purged_rows_total`, and the loop counters
    `equipment_management_outbox_relay_passes_total` and `equipment_management_outbox_purge_passes_total`, which count every
    finished pass, empty or failed ones too: they move while the loop is alive, and a test waits on them instead of sleeping.
20. **Retention.** A bounded purge deletes published rows older than `OUTBOX_RETENTION`, in batches of 500, at most 100
    batches a pass, on the same loop and the same interval as the idempotency purge (`IDEMPOTENCY_PURGE_INTERVAL`): one
    loop, the idempotency purge first and the outbox purge after it, and a failed pass of the first never skips the
    second. An unpublished row is never deleted, whatever its age.

### The contract

21. **AsyncAPI 3.0.** `apis/asyncapi.yaml` declares the one channel, one send operation, the six messages with their schemas
    and golden-equal examples, `EventHeaders`, and the Kafka key on each message. The schemas stay open to additive fields
    (no `additionalProperties: false`). Every message carries `x-no-consumer-reason` until a consumer pins the spec
    (fulfillment-execution is the intended consumer of the unit and session events, ADR 0006 decision 12). Changed
    because fulfillment-execution now consumes `EquipmentSignedOn`, `EquipmentSignedOff` and `EquipmentAvailabilityChanged`
    (its ADR 0074): those three no longer carry the extension, and `EquipmentUnitRegistered` states that it is not consumed
    because sign-on carries the capability snapshot. `make api-lint`
    and a CI job lint it with `.spectral.asyncapi.yaml`; the `spec-breaking` job diffs it from the next change on. The
    producer contract is tested: every event the use cases raise, encoded, is validated against the schemas; the examples
    equal the golden envelopes; the spec lists exactly the events the domain declares and the encoder encodes; every key
    the encoder emits is declared and every required key is emitted; the examples carry distinct ids; and a sensor fails
    when a domain event has no encoder.

### What a consumer must do

22. **The consumer obligation.** No consumer exists yet; the requirement lands on the change that adds each one:
    - **Dedupe by the CloudEvents `id`.** Delivery is at-least-once (decision 14).
    - **Keep the highest `version` per `unit_id`** (per `type_code` for `EquipmentTypeDefined`) and never apply events by
      receive order or receive time: overtaking (decision 15) and re-armed rows make receive order unreliable, `version`
      is not.
    - **Treat an equal `version` as a duplicate-safe fact.** The events of one command share their `version` and sit on
      one key, so two events with one `unit_id` and one `version` do not conflict and may arrive in either order; apply
      what each says about its own subject (a session started, a session ended, a status) and take the status from the
      one that carries the unit's status after the command.
    - **Infer nothing from silence.** A unit that was never announced is unknown.

## Consequences

- Before the first release: the topic `warehouse.equipment-management.events` is created in the infrastructure repository
  with a fixed partition count and **before the first sync**, because a group consumer started before its topic exists is
  never assigned. The count is never changed without the fleet's partition scale-up procedure, because it moves keys
  between partitions in the middle of a unit's events. The chart renders `KAFKA_BROKERS` and the `OUTBOX_*` variables, its
  grace period covers the relay's stop, and an alert watches the oldest unpublished age, the failed counter and the
  parked gauge.
- A broker that is down grows the outbox and delays publishing; nothing is lost and nothing is published twice beyond the
  at-least-once case.
- A session event that outlives a rewrite of how sessions end must still be handed the unit's version; the encoder refuses
  it otherwise, so the mistake is a failed command in a test and not a silently unordered message.
- Moving the sends out of the claim transaction is a fleet-level redesign; this service follows the fleet shape until that
  decision exists.
- A new domain event needs an encoder, a schema, a message in the spec and a golden file in the same change, or the
  sensors fail.
- The encoder package holds no decision logic beyond the mapping and the two refusals above, so it is not on the mutation
  list; the golden files, the schema checks and the sensors pin it more tightly than a mutant run would.

## Related

- [ADR 0001](./0001-equipment-management-bounded-context.md): no analytics topic and no projector (decision 7).
- [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the lock order the outbox write respects.
- [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md): the event catalogue this change builds and its
  ordering contract.
- [ADR 0007](./0007-application-layer-and-ports.md): the `EventSink` port and the unit of work.
- [ADR 0008](./0008-postgres-persistence.md): the Postgres adapter the writer joins.
- [ADR 0009](./0009-rest-surface.md): the idempotency middleware whose unit of work carries the outbox rows, and the placeholder
  sink this ADR replaces.
