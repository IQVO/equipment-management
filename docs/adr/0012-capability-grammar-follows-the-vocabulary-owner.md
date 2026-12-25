# ADR 0012: The capability grammar follows the vocabulary owner: access classes are upper case

## Status

Accepted (2026-12-25). It changes decision 3 of [ADR 0002](./0002-equipment-model-and-status-machine.md) and the
glossary line of [ADR 0001](./0001-equipment-management-bounded-context.md), both of which now carry a change note
pointing here. It touches the REST and event specs published by [ADR 0009](./0009-rest-surface.md) and
[ADR 0011](./0011-cloudevents-events-and-outbox.md); no other decision of those ADRs moves.

## Context

A capability is a namespaced grant. The vocabulary belongs to process-path-management, whose ADR 0047 writes it
down: `access:<class>` with the classes `FLOOR`, `STEP`, `LIFT_LOW`, `LIFT_HIGH` and `VNA` (upper case, underscore),
`hu:<unit>` and `equip:<type code>` in lower case. The match everywhere is exact string equality.

This context wrote one grammar for the three namespaces, `^(access|hu|equip):[a-z0-9-]{1,40}$`, and its examples
spelled `access:lift-high`. The service that dispatches work derives its needs from the layout owner's classes as
`access:LIFT_HIGH`, so no capability this service could grant could ever satisfy a derived need: a station holding the
grant of a reach truck would still be refused the high-bay task. The consumer was translating the spelling in its own
decoder as a stopgap. The owner's text is the truth, so the producer of the grant changes, not every reader.

## Decision

1. **The grammar is per namespace.**

   | Namespace | Grammar | Examples |
   |---|---|---|
   | `access:` | `[A-Z][A-Z_]{0,39}` | `access:FLOOR`, `access:LIFT_HIGH` |
   | `hu:` | `[a-z0-9-]{1,40}` | `hu:pallet` |
   | `equip:` | `[a-z0-9-]{1,40}` | `equip:reach-truck` |

   As one pattern: `^(access:[A-Z][A-Z_]{0,39}|(hu|equip):[a-z0-9-]{1,40})$`. The domain
   (`shared.Capability`, `shared.ErrInvalidCapability`) and the REST `Capability` schema say exactly this, and a test
   compares the published REST pattern with the domain rule on one list of accepted and refused values. The event
   spec states the grammar in words and carries no pattern (decision 5).
2. **The access class is a pattern, not a closed list of five.** The alternative was to accept exactly `FLOOR`,
   `STEP`, `LIFT_LOW`, `LIFT_HIGH` and `VNA`. A closed list would make this service refuse a class the owner adds
   until a release of this service ships, and the owner has said the classes are amended in its ADR. The cost is that a
   misspelled class (`LIFT_HGH`) is accepted. That is the cost ADR 0047 of the owner already accepts for its own
   catalogue, the type definition is written by a person who sees the result in the read model, and this service never
   interprets a class. The shape still refuses what was wrong yesterday: lower case, a hyphen, a digit, a leading
   underscore and a class over 40 characters. A trailing underscore (`A_`) is within the pattern and is accepted; the
   grammar is not tightened beyond the owner's wording.
3. **Nothing else about a type changes.** A type still lists at most eight grants, the domain still adds
   `equip:<type code>`, the stored list is still sorted and distinct (byte order, which the `COLLATE "C"` column
   keeps), and a type still cannot name the `equip:` capability of another type.
4. **No data to migrate.** Nothing is deployed and no environment holds a type or a session, so no stored value uses
   the old spelling. The migrations were checked: `capabilities` is a `text[] COLLATE "C"` column in
   `equipment_types` and `equipment_sessions` with no `CHECK` on its content, so no constraint encodes the old
   grammar and no migration is added.
5. **The event schemas carry no pattern.** The `capabilities` of `EquipmentTypeDefined` and `EquipmentSignedOn`
   used to carry `^(access|hu|equip):[a-z0-9-]{1,40}$`. Replacing it with the new pattern would be a breaking change
   for any consumer that pins the file: the breaking-change check treats a changed pattern as breaking, and it
   allows a dropped bound but never a pattern added or changed. A `.v2` type would leave `.v1` entries in the
   catalogue that nothing emits, and no `.v1` event was ever published. So the pattern is **dropped**, and the grammar
   is stated in words in the `description` of the property and of its items (an upper-case class such as `LIFT_HIGH`
   for `access:`, the owner's ADR 0047 naming the classes; lower case, 1 to 40 characters of a-z 0-9 and hyphen for
   `hu:` and `equip:`). Why this is sound:
   - The producer still enforces the exact grammar, in the domain (`shared.Capability`) and in the REST `Capability`
     pattern, so what a unit grants and what is published is always in the grammar. A test over every golden envelope
     and over every event the use cases raise asserts that each emitted capability satisfies the domain grammar, and
     another asserts that the event schema carries no pattern, so none is added back by accident.
   - Event schemas are open and additive: a reader tolerates what it does not know, and a consumer validates what it
     needs itself instead of relying on a pattern in a pinned copy. Capabilities are matched as exact strings.
   - It is acceptable now: no consumer pins the event spec yet, and no producer is deployed, so no event with the old
     spelling was ever written to a topic. REST keeps a pattern, and its check reports a pattern change as a warning,
     not a failure.
   - The cost is that the machine-readable event contract no longer rejects a malformed grant; only the producer
     does. A consumer that wants the check writes it.
6. **Event and REST shapes otherwise stay.** The version of the event schemas stays `v1`; no field is added, removed or
   renamed.

## Consequences

- A consumer that matches capabilities as exact strings (the dispatching service) can satisfy a derived
  `access:LIFT_HIGH` with a grant of this service, with no translation in its decoder.
- A consumer of the events validates the grammar it needs itself; the event spec pins none (decision 5).
- A client that sent `access:lift-high` now receives `422 invalid-capability`, a final problem as before.
- A new access class the owner publishes needs no change here.
- `hu:` and `equip:` keep the lower-case grammar; upper case in them is refused as before.

## Out of scope

- Validating that an `access:` class is one the owner lists (decision 2).
- Any change to the events other than the pattern and the example values.
