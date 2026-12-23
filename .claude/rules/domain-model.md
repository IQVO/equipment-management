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
- **Capability**: `access:<name>`, `hu:<name>` or `equip:<name>` (name 1 to 40 of `a-z 0-9 -`). The vocabulary belongs
  to process-path-management; this context grants `equip:<type code>` for every type and checks only the shape.
- **TypeCode** `^[a-z0-9][a-z0-9-]{0,39}$`. **UnitCode** `^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`, unique within a site.
  **TemplateID** has the shape of a type code.
- **SiteCode**, **AssociateID**, **QualificationName**: trimmed opaque tokens of 1 to 64 (qualification name 1 to 80)
  bytes of valid UTF-8 with no control character, case preserved. An associate is an opaque id: no name, contact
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
  `ErrNotOutOfService` match it too). The sign-on, sign-off, inspection and defect-report transitions are refused until the use
  cases that apply an inspection result or a session to a unit exist; the inspection model itself is in
  `internal/domain/inspection` (ADR 0003).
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
- `Snapshot` / `RestoreType` / `RestoreUnit` round-trip both; a restore re-checks every invariant and a broken record
  is `ErrInvalidSnapshot` wrapping the cause.

## Domain events

- `TypeDefined` (`Code, Name, Class, Capabilities, Limits, Licence, RequiresPreUseCheck, Checklist, Version,
  OccurredAt`): raised on definition and after every effective redefinition; carries the full definition.
- `UnitRegistered` (`UnitID, Site, UnitCode, TypeCode, Status, Version, OccurredAt`): raised when a unit is registered.
- `AvailabilityChanged` (`UnitID, Site, UnitCode, TypeCode, Status, PreviousStatus, Reason, Version, OccurredAt`):
  raised on every status change; `Status` and `Version` are those AFTER the command; `Reason` is set exactly while
  `Status` is `OUT_OF_SERVICE`.

- `PreUseInspectionRecorded` (`InspectionID, UnitID, Site, UnitCode, TypeCode, TemplateID, TemplateVersion, Associate,
  Result, FailedItemCodes, RecordedAt, ValidUntil, UnitStatus, Version`): built by `PreUseInspection.Recorded` from the
  unit as it is AFTER the result was applied. `UnitStatus` and `Version` are those after the command and equal the
  availability change of the same command; a `PASS` needs `AVAILABLE` and a `FAIL` needs `OUT_OF_SERVICE`;
  `FailedItemCodes` only on `FAIL`, `ValidUntil` only on `PASS`.

## Key use cases (internal/application/usecases)

None yet: the application layer, the persistence, the REST surface and the event encoding come after the domain. The
use case that records an inspection will check, before `Submit`, that the type requires a check, that the unit is not in
use, charging or out of service and that the submitted template version is the one the type pins (ADR 0003).
