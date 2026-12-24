# ADR 0006: Local copies, consumed contracts and the event catalogue

## Status

Accepted (2026-12-23). The catalogue lists planned types; each is marked built in the change that ships it. Nothing in it
is published or consumed yet: the use cases hand the events to an outbox port ([ADR 0007](./0007-application-layer-and-ports.md))
and the licence feed has no producer.

## Context

The fleet rules apply here as they do everywhere: every Kafka message is a CloudEvents 1.0 message in structured mode,
events leave through a transactional outbox, consumers are at-least-once and idempotent, and no context makes a
synchronous call to a sibling. This context owns equipment, units, inspections and sessions
([ADR 0001](./0001-equipment-management-bounded-context.md)); the one thing it needs from elsewhere is who holds a
licence for a type of truck, which workforce-scheduling owns. Two decisions had to be made before any adapter exists: how
foreign data is held, and what this context promises to publish, so that the consumers and the catalogue can be built
against a contract and not against code.

## Decision

### Foreign data is a local copy

1. **No synchronous call to a sibling context.** Not REST, not MCP, not A2A (the second of the rules of ADR 0001). Whatever this context
   needs from another context arrives as an event and is kept in a table of its own, which the use cases read like any
   other. A read of a foreign context at the time of a command is never an option, whatever it would save.
2. **The licence copy is the only foreign data.** It holds, per associate and qualification name, whether the licence is
   granted, from and until when, and the version of the last event applied. The qualification name on a type is opaque
   here: it is the name workforce-scheduling uses, compared byte for byte.
3. **Nothing else is copied.** Shifts and calendars are not read (freshness of a pass is a number of hours, ADR 0001
   decision 5), associates are opaque ids with no name or contact data, and the vocabulary of capabilities stays with
   process-path-management: this context checks the shape of a capability and defines none beyond `equip:<type code>`.
4. **The copy rules are the domain's and are fixed.** The highest version wins and an equal or lower one is ignored; a
   revocation of a key never seen is kept as a tombstone, so that a revoke that arrives before its grant, and one that
   arrives after, leave the same standing; a grant with a higher version after a revoke grants again; a revoke drops the
   validity window. So any order and any redelivery of the events of one key leave one standing. The versions of one key
   must be distinct, which the producer's counter guarantees.
5. **The copy decides only when the site asks.** `licence_check` is off by default and cannot be turned on before the feed
   has delivered its first event: the policy refuses the change with `licence-feed-not-live` (ADR 0005 decision 5). An
   empty copy fails closed, so without the guard a site would lock every powered truck by configuration.

### The consumed contract

6. **One contract, blocked on its producer.** The consumer of the qualification events does not exist and writes no
   `type` string until workforce-scheduling's AsyncAPI on its develop branch declares the qualification messages with
   schemas and its decision for them is merged. The exact `type` strings are copied from that file when the consumer is
   written, never from memory. What this context would like from the producer, which the producer decides: granted and
   revoked types on its existing integration topic, the associate id as key and subject, and in the data the associate
   id, the qualification name, the start and optional end of the validity and one version counter that is monotonic per
   associate and qualification across both types, codes only, additive fields only.
7. **How the consumer will behave.** It joins its group only after its topic exists. It dispatches on the full `type` and
   ignores every other type of the topic. It claims the CloudEvents `id` in a processed-events table in the same unit of
   work as the apply, so a redelivery does nothing. It skips and logs a message that fails validation, never crashes on
   it, and commits past it. Rows of the processed-events table are kept at least as long as the outbox keeps its own, and
   the retention of the topic is recorded as an assumption until it is measured. A flag keeps it off by default, and the
   first event applied is what records that the feed is live and lifts the guard of decision 5.
8. **What is built before the producer exists.** The domain of the copy and of the policy guard
   (ADRs 0004 and 0005) and the use cases that apply a grant and a revoke taking a neutral in-process command, so that
   tests feed the copy directly ([ADR 0007](./0007-application-layer-and-ports.md) decision 23). No consumer code, no
   consumed `type`, no variable in the binary.

### The published catalogue

9. **One topic, six events.** All are published on `warehouse.equipment-management.events` with the source
   `/warehouse/equipment-management`, the type `com.warehouse.wms.equipment-management.<entity>.<EventName>` and the
   data schema `urn:warehouse:equipment-management:events:<EventName>:v1`. The data is snake case, optional fields are
   omitted when absent, and a breaking change is a new `.v2` type with its own schema, never a change of an existing
   one. There is no analytics topic and no projector (ADR 0001 decision 7): nothing in the fleet requires one here, and each would be a pod.

   | Entity segment | Event | Raised by | Key and subject | Domain value |
   |---|---|---|---|---|
   | `equipmenttype` | `EquipmentTypeDefined` | a type is defined or redefined | the type code | `TypeDefined` |
   | `equipmentunit` | `EquipmentUnitRegistered` | a unit is registered | the unit id | `UnitRegistered` |
   | `equipmentunit` | `EquipmentAvailabilityChanged` | every change of a unit's status | the unit id | `AvailabilityChanged` |
   | `session` | `EquipmentSignedOn` | a session starts | the unit id | `SignedOn` |
   | `session` | `EquipmentSignedOff` | a session ends, for any reason | the unit id | `SignedOff` |
   | `inspection` | `PreUseInspectionRecorded` | an inspection is recorded, pass or fail | the unit id | `PreUseInspectionRecorded` |

   The domain values are named without the `Equipment` prefix the wire names carry; the encoder of the events change adds it.
   The first three are raised by the use cases of [ADR 0007](./0007-application-layer-and-ports.md), the inspection event
   by its inspection use case and the two session events by the session use cases there, in the order that ADR gives.
10. **The ordering contract.** Every event about a unit carries the unit's `version` and its status after the command,
    and is keyed by the unit id, so the facts about one unit share a partition. Several events of one command carry the
    same version and the same final state. A consumer keeps the highest version per unit, treats an equal version as a
    duplicate-safe fact and dedupes on the CloudEvents `id`. An inspection that leaves a unit available moves the unit's
    version and raises only `PreUseInspectionRecorded`, since no status changed (ADR 0002 decision 14).
11. **The shapes a consumer relies on.** `EquipmentSignedOn` carries the session and unit ids, the site and unit and type
    codes, the associate id (the station occupant), an optional station id, the grants snapshot (always holding
    `equip:<type code>`), optional limits, the start, whether the licence and the inspection were checked, the unit's
    status after and its version. `EquipmentUnitRegistered` and `EquipmentAvailabilityChanged` carry the site and the
    type code. Fields a sibling already consumes stay optional.
12. **Consumers.** fulfillment-execution is the intended consumer of the unit and session events, to derive the effective
    capabilities of a station from the equipment its occupant holds; until a consumer pins the specification, each
    message carries a reason why it has none, and the catalogue check in the ecosystem repository asks for that. The
    producer's side of the consumer's idempotent lease release is ADR 0004 decision 18.
13. **A consumer pins the producer.** A context that consumes these events pins this repository's AsyncAPI by commit in its
    own contract file, as this one will pin workforce-scheduling's.

## Consequences

- The use cases of ADR 0007 depend on no foreign repository and call no foreign service; the first adapter that talks to
  a sibling will be the Kafka consumer, and it is blocked.
- The catalogue is a promise, not a fact, until the events change adds the encoders, the AsyncAPI and the golden-bytes
  tests; each row moves to built there.
- A site that turns the licence check on before the feed is live is told so and nothing changes; a feed that stalls later
  is seen in the age of its last applied event, not in a published fact.
- The licence copy has a second reader in the future (workforce-management copies the same events for its own purpose);
  the two copies are independent and neither calls the other.
- If workforce-scheduling publishes the qualification events with a counter that is not monotonic per key, the copy rules
  of decision 4 do not hold and the consumer's decision must say what replaces them.

## Related

- [ADR 0001](./0001-equipment-management-bounded-context.md): the context and its boundary.
- [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the sessions, their events and the lock order.
- [ADR 0005](./0005-site-policy-and-opt-in-enforcement.md): the policy and the licence-feed guard.
- [ADR 0007](./0007-application-layer-and-ports.md): the use cases and the outbox port the events go through.
