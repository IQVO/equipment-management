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
  `ErrNotOutOfService` match it too). The sign-on, sign-off, inspection and defect-report transitions arrive with
  the session and inspection aggregates and are refused until then.
- `Snapshot` / `RestoreType` / `RestoreUnit` round-trip both; a restore re-checks every invariant and a broken record
  is `ErrInvalidSnapshot` wrapping the cause.

## Domain events

- `TypeDefined` (`Code, Name, Class, Capabilities, Limits, Licence, RequiresPreUseCheck, Checklist, Version,
  OccurredAt`): raised on definition and after every effective redefinition; carries the full definition.
- `UnitRegistered` (`UnitID, Site, UnitCode, TypeCode, Status, Version, OccurredAt`): raised when a unit is registered.
- `AvailabilityChanged` (`UnitID, Site, UnitCode, TypeCode, Status, PreviousStatus, Reason, Version, OccurredAt`):
  raised on every status change; `Status` and `Version` are those AFTER the command; `Reason` is set exactly while
  `Status` is `OUT_OF_SERVICE`.

## Key use cases (internal/application/usecases)

None yet: the application layer, the persistence, the REST surface and the event encoding come after the domain.
