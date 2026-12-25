# Domain model: ubiquitous language, aggregates, events, use cases

## Ubiquitous Language (use these exact names)

- **Equipment** is operator-handled equipment: a powered truck, a mobile aid or a device a person signs on to. It is
  NOT the automated equipment of the warehouse control layer (conveyors, sorters, shuttles), which
  fulfillment-execution reaches through its own anti-corruption layer; and not autonomous mobile robots
  (amr-fleet-control).
- **Type** (`equipment.Type`): a kind of equipment keyed by its `TypeCode`, global to the fleet. It has a class
  (`POWERED_TRUCK`, `MOBILE_AID`, `DEVICE`), the capabilities every unit of it grants, optional limits, an optional
  licence qualification name, whether a pre-use check is required and the checklist template it pins.
- **Unit** (`equipment.Unit`): one piece of equipment of a type at a site. Identity is the `UnitID` (UUID v7); the
  natural key is `(site, UnitCode)`. It holds the availability status, the out-of-service record, `last_pass_at` and
  the version every command on it counts.
- **Status**: `AVAILABLE`, `IN_USE`, `AWAITING_INSPECTION`, `OUT_OF_SERVICE`, `CHARGING`. `AWAITING_INSPECTION` means
  "has not passed a pre-use check since it was registered or since it last left service"; it is for counts, not the
  sign-on gate.
- **OutOfServiceReason**: `FAILED_INSPECTION`, `DEFECT_REPORTED` (both set by the system), `REPAIR`, `DAMAGE`,
  `MAINTENANCE`, `OTHER` (the four a person may name). A code, never free text.
- **Capability**: `access:<CLASS>`, `hu:<unit>` or `equip:<type code>`. The grammar is per namespace and follows the
  vocabulary owner (ADR 0012): the access class is upper case, `[A-Z][A-Z_]{0,39}` (`FLOOR`, `STEP`, `LIFT_LOW`,
  `LIFT_HIGH`, `VNA` today; a pattern, so a class the owner adds needs no release), and `hu:` and `equip:` take
  `[a-z0-9-]{1,40}`. The vocabulary belongs to process-path-management; this context grants `equip:<type code>` for
  every type and checks only the shape. The same pattern is in the REST `Capability` schema; the `capabilities` of
  `EquipmentTypeDefined` and `EquipmentSignedOn` state it in words and pin no pattern (ADR 0012, decision 5): never add
  one, the breaking-change check refuses it.
- **TypeCode** `^[a-z0-9][a-z0-9-]{0,39}$`. **UnitCode** `^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`, unique within a site.
  **TemplateID** has the shape of a type code.
- **SiteCode**, **AssociateID**, **StationID**, **QualificationName**: trimmed opaque tokens of 1 to 64 (qualification
  name 1 to 80) bytes of valid UTF-8 with no control character, case preserved. An associate is an opaque id: no name, contact
  data or free text enters this context.
- **Limits**: `max_load_kg`, `max_lift_height_m` (held as decimetres, `MaxLiftHeightDm`), `positions`. A zero is absent.
- **Checklist template** (`inspection.Template`): one version of a checklist, keyed by `(TemplateID, version)`, with a
  title of 1 to 80 characters and 1 to 60 items. An **item** has an `ItemCode` (the shape of a type code, unique in
  the template), a text of 1 to 200 characters written by the author, `required` and `allow_not_applicable`.
- **Answer**: `OK`, `DEFECT` or `NOT_APPLICABLE`, exactly as written. **Result**: `PASS` or `FAIL`. A required item
  answered `DEFECT` is **failed** and fails the inspection; an optional one is **advisory** and never does.
- **Pre-use inspection** (`inspection.PreUseInspection`): one checklist answered whole for one unit. It holds codes
  only: no note, no free text, no photo.
- **Freshness**: a pass covers a sign-on for 1 to 24 hours (default 8) from the pass, judged at sign-on only.
- **Session** (`session.Session`): one associate's use of one unit, `ACTIVE` or `ENDED`; its `associate_id` is the
  station occupant. **Reason**: `OPERATOR`, `SUPERVISOR` (the two a person may name), `SESSION_EXPIRED`,
  `LICENCE_REVOKED`, `LICENCE_EXPIRED`, `UNIT_OUT_OF_SERVICE`. A code, never free text.
- **Policy** (`policy.Policy`): the per-site switches `licence_check` and `pre_use_gate` (both off by default), the
  inspection validity (1 to 24 hours, default 8) and the session cap (1 to 24 hours, default 12). No stored policy
  means the defaults.
- **Standing** (`licence.Standing`): the local copy of one qualification of one associate, with a validity window and
  a version. **Verdict**: `VALID`, `MISSING`, `EXPIRED`, `NOT_YET_VALID`.
- **Version**: the optimistic-concurrency counter of an aggregate. **Clock**: tells the time; the domain never reads
  it, every command takes `now`.

## Aggregates

- **Type** (`internal/domain/equipment`, `DefineType`, `Redefine`): the class is closed; a powered truck requires a
  pre-use check and names a licence; a type that requires a check pins a checklist (template id and a version of 1 or
  more, both or neither); the name is 1 to 80 characters, trimmed; 0 to 8 grants, each a valid capability, no `equip:`
  capability of another type, and `equip:<code>` always added (stored sorted, each once); limits inside their ranges.
  `Redefine` raises the version only on an effective change (`ErrNoChange` otherwise), refuses a changed code and
  refuses a changed class while units exist (`ErrTypeHasUnits`, told by the caller).
- **Unit** (`internal/domain/equipment`, `RegisterUnit`, `TakeOutOfService`, `ReturnToService`, `StartCharging`,
  `EndCharging`): `out_of_service` exists exactly while `OUT_OF_SERVICE`; `last_pass_at` is empty while
  `OUT_OF_SERVICE` or `AWAITING_INSPECTION` and is cleared when the unit goes out of service and when it returns;
  every effective command adds one to the version; every refused command changes nothing and raises nothing. The
  transitions are in ADR 0002; any other command is `ErrIllegalTransition` (`ErrAlreadyOutOfService` and
  `ErrNotOutOfService` match it too). `SignOn` (from `AVAILABLE`, or from `AWAITING_INSPECTION` only while the gate is
  off), `SignOff` and `ReportDefect` (from `IN_USE`) and `TakeOutOfService` from `IN_USE` are there; the unit cannot see
  its session, so the session package performs the ones that leave `IN_USE` together with ending the session. The
  inspection transitions are `RecordPass` (from `AWAITING_INSPECTION` or `AVAILABLE`: sets `last_pass_at`, leaves the
  unit `AVAILABLE`; on an `AVAILABLE` unit it adds one to the version and raises no event, since no status changed)
  and `RecordFail` (from `AVAILABLE` or `AWAITING_INSPECTION`: out of service for `FAILED_INSPECTION`, pass cleared);
  both refuse every other status. The inspection model itself is in `internal/domain/inspection` (ADR 0003).
- **Template** (`internal/domain/inspection`, `Publish`, `Reconcile`): immutable once published. A version above 1
  needs the one before it (the caller says whether it exists); the same content published again is a repeat, other
  content under a published version is `ErrTemplateVersionImmutable`; items keep the author's order; an item code is
  unique in its template. `Snapshot` / `RestoreTemplate` round-trip it.
- **PreUseInspection** (`inspection.Submit`): submitted whole; there is no open state and no command on it. `Evaluate`
  refuses, in this order, an answer that is not a code, a required item with no answer, an item the template does not
  list, and `NOT_APPLICABLE` where the item does not allow it; otherwise the result is `FAIL` exactly when a required
  item is answered `DEFECT`. Immutable and append-only; the snapshot has no text field and a test pins that.
  `Fresh(lastPassAt, now, hours)` is true only when there is a pass, the window is 1 to 24 hours and `now` is
  strictly before the pass plus the window. `Snapshot` / `RestoreInspection` round-trip it and re-check that the
  result and the failed and advisory items agree with the answers.
- **Session** (`internal/domain/session`, `SignOn`, `Decide`, `Session.SignOff`, `Session.End`, `TakeOutOfService`,
  `ReportDefect`): ACTIVE exactly while its unit is `IN_USE`; version 1 while active, 2 once ended; ended exactly once,
  at or after the start, with one reason, then immutable (ending it again answers false and raises nothing); the grants
  and limits are the type's at sign-on and always hold `equip:<type code>`. `Decide` is a pure function of facts
  (unit, type, policy, the active session on the unit, the associate's active session, the licence standing) and the
  time; the first condition that holds decides: unit unknown, out of service, in use by another associate (by this one
  the existing session is the answer), charging, awaiting inspection with the gate on, the associate signed on to
  another unit, licence (missing, expired, not yet valid), no fresh pass. Malformed ids are refused first; facts that
  contradict each other are `ErrInconsistentFacts`, not a refusal. `TakeOutOfService` and `ReportDefect` end the
  active session with `UNIT_OUT_OF_SERVICE` and take the unit out of service in one step. `ReasonForLicence` maps a
  verdict to the reason a licence ends a session and `LicenceEnds` says whether a session in progress ends for the
  licence (the site checks licences, the type names that qualification, the copy no longer says valid). Freshness is
  `inspection.Fresh`. See ADR 0004.
- **Policy** (`internal/domain/policy`, `Default`, `Change`): invalid hours are `ErrInvalidPolicy` and come before the
  guard, turning `licence_check` on while the feed has never delivered is `ErrLicenceFeedNotLive` (the application
  supplies the boolean), equal settings are no change (no version), any other change adds one to the version. See ADR
  0005.
- **Standing** (`internal/domain/licence`, `Apply`, `Decide`): the highest version wins, an equal or lower version is
  ignored, a revoke of an unseen key is a tombstone, a higher grant after a revoke grants again, a revoke drops the
  window, so any order and any redelivery of the events of one key leaves the same standing. No row or a revoked row
  is `MISSING`; a start after now is `NOT_YET_VALID`; an end at or before now is `EXPIRED`. Versions must be distinct
  per key (the producer's counter is monotonic across both events).
- `Snapshot` / `RestoreType` / `RestoreUnit` / `session.Restore` / `policy.Restore` / `licence.Restore` round-trip all; a restore re-checks every invariant and a broken record
  is `ErrInvalidSnapshot` wrapping the cause.

## Domain events

- `TypeDefined` (`Code, Name, Class, Capabilities, Limits, Licence, RequiresPreUseCheck, Checklist, Version,
  OccurredAt`): raised on definition and after every effective redefinition; carries the full definition.
- `UnitRegistered` (`UnitID, Site, UnitCode, TypeCode, Status, Version, OccurredAt`): raised when a unit is registered.
- `AvailabilityChanged` (`UnitID, Site, UnitCode, TypeCode, Status, PreviousStatus, Reason, Version, OccurredAt`):
  raised on every status change; `Status` and `Version` are those AFTER the command; `Reason` is set exactly while
  `Status` is `OUT_OF_SERVICE`.
- `SignedOn` (`SessionID, UnitID, Site, UnitCode, TypeCode, AssociateID, StationID, Capabilities, Limits, StartedAt,
  LicenceChecked, InspectionChecked, UnitStatus, Version`): raised by a new session; `StationID` and `Limits` are
  omitted when absent when encoded; the key is `UnitID`.
- `SignedOff` (`SessionID, UnitID, Site, UnitCode, TypeCode, AssociateID, StationID, EndedAt, Reason, UnitStatus,
  Version`): raised when a session ends; `UnitStatus` is the unit's status after (`OUT_OF_SERVICE` for
  `UNIT_OUT_OF_SERVICE`, `AVAILABLE` otherwise). The caller publishes the session's events before the unit's.
- `PreUseInspectionRecorded` (`InspectionID, UnitID, Site, UnitCode, TypeCode, TemplateID, TemplateVersion, Associate,
  Result, FailedItemCodes, RecordedAt, ValidUntil, UnitStatus, Version`): built by `PreUseInspection.Recorded` from the
  unit as it is AFTER the result was applied. `UnitStatus` and `Version` are those after the command and equal the
  availability change of the same command; a `PASS` needs `AVAILABLE` and a `FAIL` needs `OUT_OF_SERVICE`;
  `FailedItemCodes` only on `FAIL`, `ValidUntil` only on `PASS`.

## Key use cases (internal/application/usecases)

`usecases.Service` (ADR 0007), plain inputs and views out, one unit of work per command, the aggregate's events handed
to the outbox port (`ports.EventSink`) after the save:

- **Types:** `DefineType` (`ErrTypeAlreadyDefined`, `ErrUnknownTemplate` for a pinned checklist version that is not
  published), `RedefineType` (takes the version the caller read; `ErrConcurrentUpdate`, `ErrTypeHasUnits`, `ErrNoChange`),
  `GetType`, `ListTypes`.
- **Units:** `RegisterUnit` (site policy decides AVAILABLE or AWAITING_INSPECTION; `ErrTypeNotFound`,
  `ErrUnitAlreadyRegistered`), `TakeUnitOutOfService` (a unit in use goes out of service through its session: the session
  ends with `UNIT_OUT_OF_SERVICE` first, in the same unit of work), `ReportDefect` (the same for a unit in use, with the
  reason `DEFECT_REPORTED`), `ReturnUnitToService`, `StartCharging`, `EndCharging`, `GetUnit` (with
  `InspectionValidUntil`), `ListUnits`.
- **Checklists:** `PublishTemplate` (a repeat is not an error: `Created` false), `GetTemplate`, `GetLatestTemplate`.
- **Inspections:** `SubmitInspection` checks, in order, the type requires a check, the unit is not out of service, in use
  or charging, the version answered is the one the type pins; then `Submit`; then in one unit of work stores the
  inspection, applies the result to the unit (`RecordPass` or `RecordFail`) and appends `PreUseInspectionRecorded` and
  the unit's `AvailabilityChanged` when the status changed. A FAIL takes the unit out of service whatever the policy says.
  `GetInspection`, `ListInspections` (a unit's, newest first).
- **Sessions:** `SignOn` (the design's refusals in their order; the licence row locked for share, then the unit; the
  associate already on the unit gets their session back with `Created` false and no event; a refusal burns no id; events
  `SignedOn` then the unit's `AvailabilityChanged`), `SignOff` (`OPERATOR` default or `SUPERVISOR`), `EndSession` (the
  system's reasons `SESSION_EXPIRED`, `LICENCE_REVOKED`, `LICENCE_EXPIRED`), `GetSession`, `ListSessions`,
  `GetActiveSessionForUnit`, `SweepSessions` (a pass over each site's sessions at their cap, one unit of work each, the
  locks taken again and the session checked still due).
- **Site policy:** `GetSitePolicy` (the default when none is stored), `ChangeSitePolicy` (the caller's version first, then
  the domain's refusals; the licence feed's state comes from `ports.LicenceFeed`; equal settings store nothing).
- **Licence copy:** `ApplyLicenceGrant`, `ApplyLicenceRevoke` (neutral in-process commands; `APPLIED`, `STALE_IGNORED`,
  `TOMBSTONED`; an applied event records the feed and ends the session it breaks, `session.LicenceEnds`, in the same
  unit of work). `ports.ProcessedEvents` has a twin and a contract and no caller yet.
- **Refusals** are typed errors with a stable slug and a replay class: `usecases.Describe`, `usecases.Problems`.
- **Not here yet:** the timer for a licence that runs out mid-session, the sweep loop and its endpoint, the licence feed
  consumer.

## Persistence (internal/adapters/outbound/postgres)

The Postgres adapter (ADR 0008) implements every port over pgx and `migrations/` (embedded, golang-migrate, three
numbered pairs). It passes the same repository contract as the twin on a real database
(`internal/testing/repocontract`, run by `make integration` through `internal/testing/pgtest`, testcontainers only):

- **Tables:** `equipment_types`, `equipment_units`, `checklist_templates`, `inspections`, `site_policies`,
  `equipment_sessions`, `licence_standings`, `licence_feed_state` (one row), `processed_events`. No foreign keys, no
  column for a person's name or a note, keys with the `C` collation, instants as `timestamptz` read back in UTC (the
  column keeps microseconds: the clock a binary wires hands out whole microseconds).
- **Version guard:** a save at version 0 inserts (`ON CONFLICT DO NOTHING`), any other updates `WHERE version = expected`;
  zero rows is `repository.ErrConcurrentUpdate`. A unit's natural key `(site, code)` and the two partial unique indexes
  on ACTIVE sessions (one per unit, one per associate) are the backstops; a refused insert is read back in a fixed order
  so the unit's rule is reported before the associate's.
- **Lock order:** licence copy row, then unit, then session, rows of a kind in ascending key; a type is rank 0 and never
  held with a later rank. The adapter keeps a record per unit of work and refuses a locking read out of order with
  `postgres.ErrLockOrder` before it waits. A sign-on takes the licence row for share (a revoke cannot commit between its
  read and its commit); every command that ends or changes a session takes the unit for update first.
- **Append-only:** checklist versions and inspections have no update statement and a trigger refuses one.
- **Not here:** the outbox table and encoder, idempotency, the REST surface, `cmd/api` wiring and readiness (the binary
  reads no database URL yet), roles and grants, the processed-event purge.
- **Tests:** the contract (twice, with other session settings), every pair of commands run concurrently against a seeded
  world (answers and state equal to one serial order, invariants hold, no deadlock), the named races, deterministic
  interleavings of a revoke with a sign-on and of a defect with a sign-off, the lock-order refusals and what each lock
  admits, every constraint of the schema, corrupt rows on every read path, instants, the plan of each listing, the pool.
