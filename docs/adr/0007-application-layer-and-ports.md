# ADR 0007: The application layer and its ports

## Status

Accepted (2026-12-23).

## Context

The domain is complete: shared values, types and units, checklists and inspections, the site policy, the licence copy and
the session ([ADRs 0002 to 0005](./0002-equipment-model-and-status-machine.md)). Before any adapter exists the application
layer has to say how a command runs, which ports it needs, where events leave, which refusals it gives and what an
adapter of a port owes the use cases. The Postgres adapter, the REST surface and the outbox that encodes CloudEvents are
separate changes; they must be able to start from this contract without reading the use cases. This decision covers the
types, the units and the inspections; the use cases for sessions, the site policy and the licence copy follow in a later
change and reuse everything here.

## Decision

### Shape

1. **One service, plain inputs, views out.** `usecases.Service` holds the commands (define and redefine a type; register
   a unit; take it out of service, return it to service, start and end charging; publish a checklist version; submit a
   pre-use inspection) and the queries (get and list types and units, get a checklist version or the latest, get an
   inspection and list a unit's). Inputs are plain strings and numbers; keys are parsed into domain values before any unit
   of work starts, so a malformed key never opens a transaction, and the domain checks every other value. Queries and
   commands return the DTOs of `internal/application/views`: no domain type leaves the application layer. A lift height
   stays in decimetres, as the domain holds it; the REST layer converts.
2. **Ports are interfaces only.** `internal/application/ports` declares `TypeRepo`, `UnitRepo`, `TemplateRepo`,
   `InspectionRepo`, `PolicyRepo`, `UnitOfWork`, `Clock`, `IDGenerator` and `EventSink`, and the `ErrNotFound` sentinel; the
   architecture fitness test keeps structs and functions out. The filters, keyset positions and the refusals a store gives
   (`ErrConcurrentUpdate`, `ErrUnitAlreadyRegistered`, `ErrInvalidFilter`) live in `internal/application/repository`.
3. **The policy is read here, never written.** Registering a unit needs the site's pre-use gate and a pass needs the
   site's validity window, so `PolicyRepo` exists with `Get` and `Save`. The use cases only read it, falling back to
   `policy.Default` for a site that never stored one (ADR 0005 decision 2); the use case that changes it comes later.
4. **The outbox port is an interface.** `EventSink.Append` takes the events an aggregate raised. This layer never writes
   to Kafka and does not encode: the outbox adapter of the events change type-switches on the concrete value, encodes it
   as CloudEvents and writes it in the same transaction ([ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md)).

### How a command runs

5. **One unit of work per command.** A command reads the clock once, runs inside `UnitOfWork.Do`, loads the aggregate
   under lock, calls it with the time it read, saves it with the version it loaded and appends the events it raised, all
   in the same unit. The aggregate returns its events; the use case never builds one. A command the aggregate refuses
   saves nothing and appends nothing, and a failure after some rows were saved (a failed save, a failed append) rolls the
   whole unit back, rows and events together. A test fails each port call of each command in turn and checks both.
6. **Optimistic concurrency by version.** `Save(aggregate, expectedVersion)` inserts when the expected version is 0 and
   otherwise updates only the row still holding that version. A stale version, or an insert of an identity that exists,
   is `ErrConcurrentUpdate`; the caller may retry from a fresh load and the use cases do not loop. Redefining a type
   takes the version the caller read: another stored version is `ErrConcurrentUpdate` before anything else is looked at.
7. **Natural keys.** A unit's natural key (site, unit code) is held for ever. The use case looks it up first to give an
   early, specific refusal; the repository enforces it as the backstop for a race (`ErrUnitAlreadyRegistered`). A type's
   code is its identity: defining a code that has a type is `ErrTypeAlreadyDefined`, and two writers racing on one code
   leave one winner and one `ErrConcurrentUpdate`, whose retry then sees the first.
8. **Locks.** Defining or redefining a type locks the type row for update; registering a unit locks it for share, so a
   class change waits for a registration in progress and the registration then sees the new class; every command on a
   unit locks that unit row for update, an inspection included. Policy, checklist versions and the type of a unit are read
   plain. No command takes a type lock while holding a unit lock, and none takes a unit lock and then another, so these
   commands cannot deadlock one another; the global order of ADR 0004 decision 16 (licence copy, unit, session) is kept
   for the commands that come later.

### Types and checklists

9. **A pinned checklist must exist.** Defining or redefining a type that pins a checklist version checks that it is
   published (`ErrUnknownTemplate`), after the definition itself is found valid. The check that a class cannot change
   while a type has units needs to know whether units exist, which the type cannot: the use case asks the unit
   repository and tells the domain (`ErrTypeHasUnits`).
10. **Publishing a checklist.** The use case looks up the version and its predecessor and lets the domain decide: a new
    version is stored; the same content again is a repeat that stores nothing and answers the stored version (a
    created flag tells the two apart, so a REST layer can answer 201 or 200); other content under a published version is
    `ErrTemplateVersionImmutable`; a version above 1 without its predecessor is `ErrTemplateVersionGap`. The version has
    no upper bound of its own and needs none: the gap rule makes version n exist only after n-1 publications, so the
    version of a template is as small as the number of times it was published. Publishing raises no event.

### Inspections

11. **One unit of work.** Submitting an inspection stores the inspection, applies its result to the unit and appends the
    events, in that order, in one unit of work. A PASS records the pass and leaves the unit available; a FAIL takes it out
    of service for `FAILED_INSPECTION`, whatever the site's policy says, because a recorded safety finding is never
    ignored. A FAIL is a successful record, not an error. The inspection's event is appended first, built from the unit as
    it is after the result was applied, then the unit's own `AvailabilityChanged` when the status changed; both carry the
    same version and status. A PASS on an available unit raises only the inspection's event, and the version it carries
    is the unit's new one.
12. **The preconditions, in order.** A malformed associate, site or unit code is refused before a unit of work opens.
    Then: the unit does not exist (not found); the type requires no check (`ErrInspectionNotRequired`); the unit is out of
    service (`ErrUnitOutOfService`), in use (`ErrUnitInUse`) or charging (`ErrUnitNotAvailable`); the checklist version
    answered is not the one the type pins (`ErrTemplateVersionStale`); then the evaluation's own refusals, in the order
    ADR 0003 gives them. The order is part of the contract, so a request that is wrong in two ways always gets the same
    problem.
13. **A unit in use is not inspected.** Mid-shift a defect is reported, not inspected: the operator's defect report takes
    the unit out of service and ends the session together. An inspection therefore never has a session to end, and no rule beyond the status table of ADR 0002 is added here.
14. **Taking a unit out of service while it is in use is refused for now.** A unit in use has a session, and only the
    session may end its use, in the same unit of work, before the unit leaves service. This layer has no session yet, so
    it answers `ErrUnitInUse` and changes nothing, and never calls the unit's own method on a unit that may be in use.
    The change that adds the sessions replaces the refusal by ending the session first.

### Errors, lists and the twin

15. **Errors are typed and have stable slugs.** The domain sentinels reach the caller unchanged, wrapped for context
    (`errors.Is` works through the wrapping), and the application adds its own: `ErrTypeAlreadyDefined`,
    `ErrTypeNotFound` (a not-found too), `ErrUnknownTemplate`, `ErrUnitInUse`, `ErrUnitOutOfService`, `ErrUnitNotAvailable`,
    `ErrInspectionNotRequired`, `ErrTemplateVersionStale`, `ErrInvalidQuery` and `ErrInconsistentData`. `usecases.Describe`
    maps every error a request can cause to a slug and to whether a replay can only get the same answer (final) or may
    succeed later (retryable); the REST layer maps slugs to problem types and statuses and a test there will check that its
    specification names each. An error with no slug (a failed store, `ErrInconsistentData`) is a failure of this service,
    not of the request. The slugs are:

    | Slug | Class | Slug | Class |
    |---|---|---|---|
    | `type-already-defined` | final | `unit-in-use` | retryable |
    | `invalid-type` | final | `unit-out-of-service` | retryable |
    | `invalid-capability` | final | `unit-not-available` | retryable |
    | `invalid-limits` | final | `inspection-not-required` | retryable |
    | `unknown-template` | final | `template-version-stale` | retryable |
    | `not-found` | retryable | `template-version-immutable` | final |
    | `type-not-found` | retryable | `template-version-gap` | retryable |
    | `concurrent-update` | retryable | `invalid-template` | final |
    | `type-has-units` | final | `required-item-unanswered` | final |
    | `no-change` | retryable | `unknown-item` | final |
    | `unit-already-registered` | final | `not-applicable-not-allowed` | final |
    | `invalid-unit` | final | `invalid-answer` | final |
    | `unknown-out-of-service-reason` | final | `invalid-associate-id` | final |
    | `already-out-of-service` | retryable | `invalid-inspection` | final |
    | `not-out-of-service` | retryable | `invalid-query` | final |
    | `illegal-transition` | retryable | | |

    An error that matches two entries is described by the more specific one: a missing type before a missing record, the
    associate before an invalid inspection. An inspection id that is not a UUID names nothing and is a not-found.
16. **Keyset paging.** Lists are ordered by code (types, units; bytewise, so a Postgres column needs the `C` collation) and
    by recording instant then id, newest first (a unit's inspections). A page holds at most 500 rows and the default is
    100; a limit outside 1 to 500, a class or status that does not exist and a cursor that is not this list's are
    `ErrInvalidQuery`. A cursor is opaque to callers: a versioned token holding the sort key of the last row. The use case
    reads one row more than the page to know whether a next page exists. The limit, the cursor and the trimming are one
    small pure package, `internal/application/paging`, which is why it is mutation tested.
17. **The in-memory twin is for tests only.** `internal/adapters/outbound/memory` implements every port, with a fixed
    clock and a sequential id generator. A runtime binary never imports it (the runtime fitness test fails a `cmd/` file
    that does). Its unit of work snapshots the state and restores it when the function fails or panics. The real clock and
    the real UUID v7 generator, and the Postgres adapter, arrive with the changes that wire a binary.
18. **The repository contract is the adapter obligation.** `internal/testing/repocontract` is one suite run against the
    twin and, in the next change, against Postgres on a real database. It covers: misses as `ErrNotFound`; the round trip
    of every aggregate (a limit of zero stays absent, instants compare as instants whatever zone they were written in,
    the author's order of checklist items); the insert and the version guard; the unit's natural key, case sensitive and
    per site; bytewise order and keyset paging without a duplicate or a skip when rows are added between pages; every
    filter; that a pending event is not saved; that the inspection port has no way to change a record; the unit of work
    committing, rolling back on error and on panic, keeping earlier commits and joining a nested unit; events in the
    order appended; and racing writers: one winner for one type code, one winner for one unit key, locked updates
    serialised with none refused, and stale updates with one winner. An adapter that does not pass it is not finished, and
    the concurrency cases must run against a real database: a lookup followed by an insert, or a lock that takes no row
    lock, passes every single-threaded case.

## Consequences

- The use cases are tested on the twin with example tests, a model-based property test against a plain reference that
  re-states the status table and the order of refusals, and a test that fails each port call in turn; the Postgres adapter
  is tested by the same contract, so a behaviour the twin has and the database lacks fails in the adapter's change.
- Idempotency of retried requests belongs to the HTTP adapter and is not part of the use cases. Each inspection and each
  availability command is a logically new command, so its key is minted per attempt and never derived from the unit
  (ADRs 0002 and 0003); the state is the backstop.
- Submitting an inspection mints its id before the evaluation, so a refused submission burns an id. Ids are cheap and
  never reused, and a use case that minted them afterwards would have to evaluate twice.
- Taking a unit out of service while it is in use is refused until the sessions arrive (decision 14); the defect report
  and the sessions' forced ends are the only ways out of `IN_USE` that end the session, and they come with that change.
- A use case that reads two things plain (the type of a unit and its policy) can race a change of either; the answer is
  consistent with one of the two orders, and the unit lock keeps the unit itself consistent.
- Template versions and inspections are never deleted, so the tables only grow; retention is a later decision.

## Related

- [ADR 0002](./0002-equipment-model-and-status-machine.md): the status machine the unit commands follow.
- [ADR 0003](./0003-pre-use-inspection-and-freshness.md): the inspection, its evaluation and the order of its refusals.
- [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the lock order and the sessions that follow.
- [ADR 0005](./0005-site-policy-and-opt-in-enforcement.md): the policy the use cases read.
- [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md): what leaves through the outbox port.
