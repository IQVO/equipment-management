# ADR 0001: equipment-management as the owner of operator-handled equipment

## Status

Accepted (2026-12-22).

## Context

Work in a warehouse is limited by what a person can use to do it, and the fleet does not know about that
equipment.

| Question | Owner today |
|---|---|
| What can this station do? | fulfillment-execution: a station is registered with a flat list of capability strings, and a task is leased only to a station that holds every capability the task requires |
| Which automated equipment is on the floor and what is it doing? | The warehouse control layer (fulfillment-execution reaches it through an anti-corruption layer, its ADR 0015) and amr-fleet-control for autonomous mobile robots |
| Which named associates are qualified, and until when? | workforce-scheduling (qualifications with validity) |
| Which trucks, carts and handhelds exist, are they fit to use, and who is driving which one now? | nobody |

Symptoms: a capability such as `reach-truck` on a station is a string somebody typed, so it says nothing about
whether a reach truck exists, passed its pre-use check, is out of service, or who is driving it; an associate who
signs on to a truck is not recorded anywhere; a defect found mid-shift cannot take the truck out of use for the
next driver. The regulation that governs powered industrial trucks (OSHA 29 CFR 1910.178(q)(7)) requires a truck to
be examined before it is placed in service, at least daily and after each shift on a round-the-clock basis, and
not to be placed in service while a condition adversely affects its safety. This context is where that fact lives.

## Decision

Introduce `equipment-management` as a new bounded context in the WMS subdomain (CloudEvents type
`com.warehouse.wms.equipment-management.<entity>.<EventName>`, source `/warehouse/equipment-management`, topic
`warehouse.equipment-management.events`).

### Bounded context canvas

| Field | Value |
|---|---|
| Name | equipment-management (ubiquitous language: Equipment Management) |
| Purpose | Know which operator-handled equipment exists, whether each unit is fit to be used, and who is using it, and publish that so a station's capabilities follow the equipment its occupant holds. |
| Strategic classification | **Supporting subdomain**. Nobody competes on a register of trucks, but the fleet needs one that fits its own events and stations, and a bought product would not know the station. |
| Tier | WMS: it records what exists and who holds it; it never releases, sequences or directs work. |
| Owns | Equipment types (class, granted capabilities, optional limits, licence qualification name, pre-use check requirement and the checklist template it pins); equipment units per site with their availability status and out-of-service reason; pre-use inspections and their checklist templates; equipment sessions (who signed on to which unit, from when to when); a per-site enforcement policy; a local copy of the licences associates hold. |
| Does NOT own | The vocabulary of capabilities (process-path-management). Which associates hold a licence and its validity (workforce-scheduling). What a task needs and whether a station may lease it (fulfillment-execution). Fixed fixtures such as scales and packing benches: they stay station capabilities. Autonomous mobile robots (amr-fleet-control). Automated equipment under the warehouse control layer. Maintenance work orders and repair history, fuel and charge telemetry, fleet purchasing and depreciation. |
| Richest aggregate | `Unit` (package `equipment`). |
| Binaries | `cmd/api` first; a read-only `cmd/mcp` last. |

### The eight decisions this context lives by

1. **A global type, a site-homed unit.** An equipment type is keyed by its code and is the same everywhere (a
   reach truck is one type at every site). A unit lives at one site and is keyed by the site and its unit code;
   it also has a UUID v7 `unit_id`, minted by this context, which other contexts use.
2. **An inspection is a record, never an open state.** A pre-use inspection is submitted whole, with every
   answer in one request, and is immutable and append-only. Its result is computed by the command. Nothing can
   be left half done, so nothing can stall waiting for someone to finish it.
3. **A session is its own aggregate and the unit is its lock.** Who signed on to a unit is an `EquipmentSession`;
   every command that touches a unit or its session locks the unit row first and counts the unit's version, so
   there is one lock order and one event order per unit.
4. **Every unit event says where the unit ended up.** Every event about a unit carries the unit's `version` and
   its `status` after the command, and the Kafka key and the CloudEvents subject are the `unit_id`. A consumer
   keeps the highest version it has seen; two events of one command carry the same version and the same final
   state, so an equal version is a duplicate-safe fact.
5. **Freshness is a number of hours from the last pass.** An inspection is fresh for 1 to 24 hours (default 8)
   from the unit's last PASS, judged at sign-on only. No shift calendar is read and no timer runs; a session that
   outlives its pass is not ended by it.
6. **Enforcement is a per-site switch, off by default.** A site turns on `licence_check` and `pre_use_gate`
   separately. A site that sets nothing sees only the checks on the unit's own state (a unit out of service or
   charging cannot be signed on to). A failed inspection always takes the unit out of service, policy or not.
7. **No analytics topic and no projector.** This context publishes one topic. Utilization and downtime can be
   computed from the session and availability events by whoever owns the measurement; a second topic and a
   projector would add pods without a consumer.
8. **The read-only MCP server comes last and ships off.** It is a separate binary in a second pod behind a chart
   switch that defaults to off, so the first release does not spend a pod on it.

### Rules this context lives by

1. Associates are opaque ids. No names, contact data, free text or photos; an inspection holds answer codes only,
   and an out-of-service reason is a code.
2. No synchronous REST, MCP or A2A call to a sibling context. The licences associates hold arrive as events into a
   local copy; the copy is not read while the licence check is off.
3. Equipment is not authority: this context states what exists and who holds it. Whether a station may lease a
   task is decided by fulfillment-execution from the capabilities this context publishes.
4. No authentication or authorization (a fleet-wide rule).
5. Every Kafka message is a CloudEvents 1.0 structured-mode message; new payload fields are optional and omitted
   when absent.

### Glossary

- **Equipment** in this context means operator-handled equipment: a powered truck, a mobile aid or a device that a
  person signs on to and uses. It is not the automated equipment of the warehouse control layer (conveyors,
  sorters, shuttles), which fulfillment-execution reaches through its own anti-corruption layer (its ADR 0015) and
  which is not modelled here.
- **Type**: a kind of equipment, with a class (`POWERED_TRUCK`, `MOBILE_AID`, `DEVICE`), the capabilities every
  unit of it grants, optional limits and the licence it needs.
- **Unit**: one piece of equipment of a type at a site.
- **Capability**: a namespaced grant, `access:<CLASS>` (upper case, for example `LIFT_HIGH`), `hu:<unit>` or
  `equip:<type>` (lower case). This context grants `equip:<type code>` for every type and validates the shape of the
  others; the vocabulary belongs to process-path-management. *Change note (ADR 0012):* the class was first written in
  lower case with a hyphen; it was changed because the vocabulary owner writes it upper case.
- **Session**: the period an associate is signed on to a unit.
- **Pre-use inspection**: a checklist answered before a unit is placed in service.
- **Out of service**: a unit that is not to be used, with a reason code and the time it left service.

## Consequences

- A new deployable (`cmd/api` now, `cmd/mcp` later): pod headroom on the cluster must be checked before a deploy.
- Consumers that follow a unit keep the highest `version` per `unit_id`; the version and the status after the
  command make that safe without reading anything back.
- The licence check cannot be turned on before the licence feed exists. Until then the policy value is refused with
  a clear problem rather than silently passing.
- Equipment types are global, so a site cannot give a type its own limits. A per-site override can be added later
  without changing the type.
- A unit is never deleted. Scrapping a unit is not modelled; a unit that is gone for good is taken out of service
  with reason `OTHER`.

## Alternatives rejected

- Keep equipment inside the station aggregate of fulfillment-execution: it would tie a register of trucks, their
  inspections and their drivers to the task-leasing context, and every site would need that context to change for
  an equipment rule.
- Put it in workforce-scheduling: a truck is not a person, and inspections and sessions change many times a shift,
  where schedules change over days.
- Model a unit's inspection as an open record that is completed later: an open inspection can be left open for
  ever, and a unit would stay in a state nobody owns.
