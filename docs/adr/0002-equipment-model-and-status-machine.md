# ADR 0002: The equipment model: types, units and the availability status machine

## Status

Accepted (2026-12-22).

## Context

ADR 0001 makes this context the owner of which operator-handled equipment exists, whether each unit is fit to use
and who is using it. Before any use case, adapter or event encoding exists, the domain needs a precise model of the
two things everything else hangs on: the type of a kind of equipment and the unit of that type kept at a site. It
also needs one closed status machine for a unit that the inspection, the session and the out-of-service commands
can all move, so that each of them is a transition of one table instead of a rule of its own.

## Decision

### The type

1. **Identity.** A `Type` is keyed by its code, `^[a-z0-9][a-z0-9-]{0,39}$`, and carries a version. The code never
   changes. The type is global: one definition for the whole fleet (ADR 0001 decision 1).
2. **Class.** The class is closed: `POWERED_TRUCK`, `MOBILE_AID`, `DEVICE`. A powered truck requires a pre-use
   check and names a licence; a mobile aid and a device may do either.
3. **Capabilities.** A type lists up to eight grants, each `^(access:[A-Z][A-Z_]{0,39}|(hu|equip):[a-z0-9-]{1,40})$`, and the domain
   always adds `equip:<code>`, so a type can never grant nothing. The stored list is sorted and holds each grant
   once. A type may not list the `equip:` capability of another type: `equip:<code>` is the one equipment grant a
   type makes, and it is its own. This context checks the shape of a grant and never defines a name beyond
   `equip:<code>`; the vocabulary belongs to process-path-management.

   *Change note (ADR 0012):* decision 3 first read `^(access|hu|equip):[a-z0-9-]{1,40}$`, one lower-case grammar for
   the three namespaces. It was changed because the vocabulary owner writes the access classes in upper case
   (`FLOOR`, `STEP`, `LIFT_LOW`, `LIFT_HIGH`, `VNA`), so a grant spelled `access:lift-high` could never match a need
   derived from them. `access:` now takes `[A-Z][A-Z_]{0,39}`; `hu:` and `equip:` keep `[a-z0-9-]{1,40}`.
4. **Limits.** Three optional limits, each omitted when absent: `max_load_kg` 1 to 100000, `max_lift_height_m` 0.1
   to 30.0 in one decimal (held as a whole number of decimetres, 1 to 300), `positions` 1 to 64.
5. **Licence.** An optional qualification name of 1 to 80 bytes, opaque to this context: it is the name of a
   qualification kept elsewhere, compared byte for byte.
6. **Pre-use check.** `requires_pre_use_check` says whether a unit of the type is inspected before use. A type that
   requires it pins a checklist template: a template id (`^[a-z0-9][a-z0-9-]{0,39}$`) and a version of 1 or more,
   both or neither. A type that does not require it may still pin one.
7. **Name.** 1 to 80 characters of valid UTF-8 with no control character; surrounding space is trimmed.
8. **Redefining.** Defining a type makes version 1; each effective redefinition adds one and raises `TypeDefined`
   with the full definition. A redefinition that changes nothing is refused (`ErrNoChange`) and raises nothing. The
   class cannot change once the type has a unit (`ErrTypeHasUnits`): units are never deleted, so the refusal is
   permanent. The caller says whether units exist, because the type does not know.

### The unit

9. **Identity.** A `Unit` has a UUID v7 id, minted by the application, and the natural key (site, unit code) with
   the unit code `^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`. It names its type by code. A unit belongs to one site for
   good. The unit carries the version of every command that concerns it (ADR 0001 decision 3).
10. **One representation of out of service.** `out_of_service` (a reason and the instant) exists exactly while the
    status is `OUT_OF_SERVICE`. The reasons are closed: `FAILED_INSPECTION`, `DEFECT_REPORTED`, `REPAIR`,
    `DAMAGE`, `MAINTENANCE`, `OTHER`. A person naming a reason may choose only `REPAIR`, `DAMAGE`,
    `MAINTENANCE` or `OTHER`; the first two are set by the inspection and the defect report. A reason is a code,
    never free text, and there is no expected return time because nothing would act on one.
11. **The last pass.** `last_pass_at` is when the unit last passed a pre-use check since it last left service. It
    is empty while the unit is `OUT_OF_SERVICE` or `AWAITING_INSPECTION` and is cleared when a unit goes out of
    service and when it returns, so a repair always needs a new pass.
12. **`AWAITING_INSPECTION` has one meaning:** the unit has not passed a pre-use check since it was registered or
    since it last left service. It is a status for counts and dashboards, not the sign-on gate: freshness is the
    gate (ADR 0001 decision 5). That is why changing a site's policy rewrites no statuses.
13. **Registering.** A unit starts `AWAITING_INSPECTION` when its type requires a pre-use check and the site's
    gate is on, `AVAILABLE` otherwise, at version 1, and raises `UnitRegistered`.

### The status machine

The status is closed: `AVAILABLE`, `IN_USE`, `AWAITING_INSPECTION`, `OUT_OF_SERVICE`, `CHARGING`. These are all the
transitions; every other command from every other status is `ErrIllegalTransition`. The last column says which
part of the model owns the command.

| From | Command | To | Owner |
|---|---|---|---|
| (none) | register, type requires a check and the gate is on | `AWAITING_INSPECTION` | unit |
| (none) | register, otherwise | `AVAILABLE` | unit |
| `AWAITING_INSPECTION` | inspection PASS | `AVAILABLE`, sets `last_pass_at` | inspection |
| `AVAILABLE` | inspection PASS | `AVAILABLE`, refreshes `last_pass_at` | inspection |
| `AVAILABLE`, `AWAITING_INSPECTION` | inspection FAIL | `OUT_OF_SERVICE`, reason `FAILED_INSPECTION` | inspection |
| `AVAILABLE` | sign-on | `IN_USE` | session |
| `AWAITING_INSPECTION` | sign-on, only while the site's gate is off | `IN_USE` | session |
| `IN_USE` | sign-off | `AVAILABLE` | session |
| `IN_USE` | defect report | `OUT_OF_SERVICE`, reason `DEFECT_REPORTED`; the session ends in the same unit of work | session |
| `IN_USE` | take out of service | `OUT_OF_SERVICE`; the session ends first, in the same unit of work | session |
| `AVAILABLE`, `AWAITING_INSPECTION`, `CHARGING` | take out of service (`REPAIR`, `DAMAGE`, `MAINTENANCE`, `OTHER`) | `OUT_OF_SERVICE` | unit |
| `OUT_OF_SERVICE` | return to service, type requires a check and the gate is on | `AWAITING_INSPECTION`, clears `out_of_service` and `last_pass_at` | unit |
| `OUT_OF_SERVICE` | return to service, otherwise | `AVAILABLE`, clears `out_of_service` and `last_pass_at` | unit |
| `AVAILABLE` | start charging | `CHARGING` | unit |
| `CHARGING` | end charging | `AVAILABLE` | unit |

14. **What the domain refuses.** The unit implements every row of the table, and every other command from every
    other status is `ErrIllegalTransition`. The rows owned by the inspection are `RecordPass` and `RecordFail`
    (see [ADR 0003](./0003-pre-use-inspection-and-freshness.md)): a pass sets `last_pass_at` and leaves the unit
    `AVAILABLE`; a fail takes it out of service for `FAILED_INSPECTION` and clears the pass. A pass on a unit that
    is already `AVAILABLE` refreshes `last_pass_at` and adds one to the version, but changes no status, so it raises
    no `AvailabilityChanged` (that event is raised on every change of status and on no other); the inspection's own
    event carries the unit's version after the command. A unit that is in use, charging or out of service is not
    inspected: both commands refuse it. The rows owned by the session (sign-on, sign-off, defect report, and taking
    a unit out of service while it is `IN_USE`) arrived with
    [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the unit implements them and the
    session package performs the ones that leave `IN_USE` together with the end of the session. Sign-on from
    `AWAITING_INSPECTION` is a legal transition only while the site's gate is off.
15. **Two refusals have names.** `ErrAlreadyOutOfService` and `ErrNotOutOfService` are illegal transitions that
    say which way the refusal went, so the REST layer can map them to their own problem types. Both match
    `ErrIllegalTransition` under `errors.Is`.

### Events and time

16. **Events are values that say where the unit ended up.** `TypeDefined`, `UnitRegistered` and
    `AvailabilityChanged` are returned by `PullEvents`. A unit event carries the unit's `Version` and its `Status`
    after the command; `AvailabilityChanged` also carries the previous status and, exactly while the status is
    `OUT_OF_SERVICE`, the reason. `TypeDefined` carries the whole definition. The CloudEvents encoding is a later
    decision.
17. **Commands take the time.** An aggregate never reads a clock; every command takes `now`, which stamps the
    events and the out-of-service instant. `shared.Clock` is the interface the application reads.
18. **Snapshots re-check everything.** `Snapshot` and `Restore` round-trip a type and a unit; a restore re-checks
    every invariant above, and a stored record that breaks one is `ErrInvalidSnapshot`, wrapping the cause.

### Load rules

19. **No timer in this model.** The waiting states are `OUT_OF_SERVICE`, `CHARGING` and `AWAITING_INSPECTION`.
    Nothing moves a unit out of any of them on its own, and nothing flags an overdue return; the stall is a gauge
    for whoever watches the floor, not a fact. This is accepted, as it is for locations out of service in
    facility-layout.
20. **A person relies on `IN_USE`.** Every command that takes a unit out of `IN_USE` publishes the end of the
    session and the availability change in the same transaction (ADR 0001 decision 3).
21. **Idempotency keys.** A unit goes out of service many times, so each out-of-service, return and charging
    command is a logically new command and needs its own key; the status machine is the backstop and refuses a
    repeat (`ErrAlreadyOutOfService`, `ErrNotOutOfService`, `ErrIllegalTransition`).

## Consequences

- The domain is pure Go in `internal/domain/shared` (the codes, ids, version and `Clock`) and
  `internal/domain/equipment`; the use cases, persistence, REST and event encoding follow in later work.
- The status enum and every transition of the table are callable: the inspection rows (`RecordPass`,
  `RecordFail`) and the session rows (ADR 0004). The use case that applies an inspection result checks what the
  unit cannot see (the type requires a check, the checklist version is the pinned one) before it calls them.
- Because a type may not list another type's `equip:` capability, a type cannot be made to look like another type
  to a station that matches on `equip:`.
- A type that has units cannot change class, so a mistake in a class is fixed by a new type and a new unit, not by
  an edit.
- `max_lift_height_m` is held in decimetres inside the domain so the limit is an integer; the REST and event
  layers translate it.
- No expected return time and no unit decommissioning exist. A unit gone for good is taken out of service with
  reason `OTHER` until a one-way decommission decision is made.

## Related

- [ADR 0001](./0001-equipment-management-bounded-context.md): the context, its boundary and its eight decisions.
