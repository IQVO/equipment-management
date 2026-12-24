# ADR 0007: The application layer and its ports

## Status

Accepted (2026-12-23). Decisions 19 to 26 and the changes they make to decisions 2, 3, 8, 14, 15, 17 and 18 were added on
2026-12-24 with the use cases for sessions, the site policy and the licence copy.

## Context

The domain is complete: shared values, types and units, checklists and inspections, the site policy, the licence copy and
the session ([ADRs 0002 to 0005](./0002-equipment-model-and-status-machine.md)). Before any adapter exists the application
layer has to say how a command runs, which ports it needs, where events leave, which refusals it gives and what an
adapter of a port owes the use cases. The Postgres adapter, the REST surface and the outbox that encodes CloudEvents are
separate changes; they must be able to start from this contract without reading the use cases. This decision covers the
types, the units and the inspections (decisions 1 to 18); decisions 19 to 26 add the use cases for sessions, the site
policy and the licence copy, which reuse everything before them.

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
   `InspectionRepo`, `PolicyRepo`, `SessionRepo`, `LicenceRepo`, `LicenceFeed`, `ProcessedEvents`, `UnitOfWork`, `Clock`,
   `IDGenerator` and `EventSink`, and the `ErrNotFound` sentinel; the architecture fitness test keeps structs and functions
   out. The filters, keyset positions and the refusals a store gives (`ErrConcurrentUpdate`, `ErrUnitAlreadyRegistered`,
   `ErrUnitHasActiveSession`, `ErrAssociateHasActiveSession`, `ErrInvalidFilter`) live in `internal/application/repository`.
3. **The policy is read everywhere and written by one use case.** Registering a unit needs the site's pre-use gate, a pass
   needs the site's validity window and a session the site's cap, so every use case reads the policy through `PolicyRepo`,
   falling back to `policy.Default` for a site that never stored one (ADR 0005 decision 2). Only `ChangeSitePolicy`
   (decision 22) writes it.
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
   by the commands of decisions 19 to 24.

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
14. **A unit in use leaves service through its session.** Taking a unit out of service while it is in use does not refuse:
    the session ends first, in the same unit of work (decision 21). This layer never calls the unit's own method on a unit
    that may be in use.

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
    associate before an invalid inspection, a licence event before the associate or qualification it names. An inspection
    or session id that is not a UUID names nothing and is a not-found. The sessions, the policy and the licence copy add
    the slugs of decision 25. `unit-in-use` stays: an inspection of a unit in use and a sign-on to a unit another associate
    holds both answer it.
16. **Keyset paging.** Lists are ordered by code (types, units; bytewise, so a Postgres column needs the `C` collation) and
    by recording instant then id, newest first (a unit's inspections). A page holds at most 500 rows and the default is
    100; a limit outside 1 to 500, a class or status that does not exist and a cursor that is not this list's are
    `ErrInvalidQuery`. A cursor is opaque to callers: a versioned token holding the sort key of the last row. The use case
    reads one row more than the page to know whether a next page exists. The limit, the cursor and the trimming are one
    small pure package, `internal/application/paging`, which is why it is mutation tested.
17. **The in-memory twin is for tests only.** `internal/adapters/outbound/memory` implements every port, with a fixed
    clock and a sequential id generator that mints session ids too. A runtime binary never imports it (the runtime fitness test fails a `cmd/` file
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
    serialised with none refused, and stale updates with one winner, and, for the sessions, the licence copy and the
    processed events, the cases of decision 26. An adapter that does not pass it is not finished, and
    the concurrency cases must run against a real database: a lookup followed by an insert, or a lock that takes no row
    lock, passes every single-threaded case.

### Sessions, the site policy and the licence copy

19. **Sign-on.** `SignOn` parses the associate, the optional station and the unit key before a unit of work opens, then
    reads in the order of ADR 0004 decision 16: the unit, its type and the site's policy plain; the associate's licence
    row for share, only when the policy checks licences and the type names one; the unit for update, read again; then the
    active session on the unit and the associate's active session. `session.Decide` gives the refusals in the design's
    order and the answer for the associate already on the unit, who gets that session back with `Created` false, no event
    and no write, under any key. A new session mints its id after the decision, so a refusal burns no id, saves the
    session and the unit and appends `SignedOn` and then the unit's `AvailabilityChanged`. A sign-on that lost a race to the
    store's two active-session rules is answered as the refusal it would have been had it come second (`ErrUnitInUse` or
    `ErrAssociateAlreadySignedOn`, the store's error kept in the chain), which is row 8 of ADR 0004. A site that checks no
    licence takes no licence lock.
20. **Ending a session.** `SignOff` takes the reasons a person may name (`OPERATOR`, the default, or `SUPERVISOR`) and
    `EndSession` the reasons the system names (`SESSION_EXPIRED`, `LICENCE_REVOKED`, `LICENCE_EXPIRED`); any other is
    `ErrInvalidReasonCode` before a unit of work opens, and `UNIT_OUT_OF_SERVICE` belongs to decision 21. Both read the
    session plain to learn its unit, lock the unit, lock the session and read it again, and end it with
    `Session.SignOff`; a session that ended in between, or before, is answered as stored with its first reason and raises
    nothing, so a forced end that raced the operator is no error. The unit keeps its pass. Events: the end, then the
    unit's change. `GetSession`, `ListSessions` (a site's, newest first, optionally of one status, associate or unit; a
    unit that does not exist is a not-found; "what am I signed on to" is the associate with status `ACTIVE`) and
    `GetActiveSessionForUnit` (`ErrNoActiveSession`, a not-found too) are the queries.
21. **Leaving service through the session.** `TakeUnitOutOfService` and the new `ReportDefect` lock the unit, and when it is
    in use its active session, and call `session.TakeOutOfService` or `session.ReportDefect`, which end the session with
    `UNIT_OUT_OF_SERVICE` and move the unit in one step. The session is saved with the unit and the events are the end then
    the unit's change; a unit not in use raises the unit's change only. A unit in use with no active session, or the
    reverse, is stored data contradicting itself: the session package refuses it as inconsistent facts, which has no slug,
    and nothing changes. An inspection never has a session to end (decision 13), so a FAIL ends no session.
22. **The site policy.** `GetSitePolicy` answers the default when none is stored. `ChangeSitePolicy` takes the version the
    caller read (0 for a site that stored none) and refuses another one as `ErrConcurrentUpdate` before anything else; the
    domain then refuses hours outside 1 to 24 (`ErrInvalidPolicy`) and turning the licence check on while the feed never
    delivered (`ErrLicenceFeedNotLive`, retryable), the application supplying whether it did from `LicenceFeed`. Settings
    equal to the stored ones answer the policy as it is and store nothing, the default included. Nothing is published.
23. **The licence copy.** `ApplyLicenceGrant` and `ApplyLicenceRevoke` take a neutral in-process command (no CloudEvents
    type, no consumer; ADR 0006 decision 8), validate it before a unit of work opens (`ErrInvalidEvent`, final) and fold it
    with `licence.Apply` under the licence row's lock; the outcome is `APPLIED`, `STALE_IGNORED` or `TOMBSTONED`, so a
    replay and any order of one key's events leave the same row. An event that changed the copy records the feed's last
    delivery, which is what lifts the guard of decision 22, and then ends the associate's active session in the same unit
    of work when `session.LicenceEnds` says so: the site checks licences, the unit's type names this qualification and the
    copy no longer lets the associate use it (`LICENCE_REVOKED` for a copy that is revoked or not yet valid,
    `LICENCE_EXPIRED` for one that ran out). A grant of a higher version that shortens the window past now ends it as an
    expiry. The licence row, then the unit, then the session are locked in that order. `ProcessedEvents` is a port with a
    twin and a contract and no caller yet: the consumer of a later change claims the event id in the same unit of work it
    applies the event in, which the nested unit of work makes one.
24. **The session cap sweep.** `SweepSessions(limit)` looks at no more than `limit` candidates (default 100, 1 to 500), site
    by site in ascending order and oldest first within a site, each site against its own cap. A candidate is chosen without
    a lock and ended in a unit of work of its own: the unit and the session are locked, the session is read again and the
    policy too, and it ends with `SESSION_EXPIRED` only if it is still active and still due, so a second replica, a
    sign-off that got there first or a site that raised its cap finds nothing to do. A candidate that fails is counted and
    the pass goes on; the errors come back joined with the counts of what ended. The loop and the endpoint that call it
    belong to the REST change. Not built here: the timer for a licence that runs out mid-session with no event (ADR 0004
    decision 17). A grant that shortens the window ends the session at once (decision 23), but a window that simply runs
    out is seen by no use case yet.
25. **Slugs added.** Retryable: `inspection-required`, `associate-already-signed-on`, `licence-missing`, `licence-expired`,
    `licence-not-yet-valid`, `no-active-session` and `licence-feed-not-live`. Final: `invalid-station-id`,
    `invalid-reason-code`, `invalid-policy` and `invalid-licence-event`. The nine refusals of a sign-on map one to one:
    `not-found`, `unit-out-of-service`, `unit-in-use`, `unit-not-available`, `inspection-required` (rows 4 and 7),
    `associate-already-signed-on` and the three licence refusals. The refusal of rows 4 and 7 is a
    `*session.InspectionRequired`, whose `errors.As` gives the REST layer the instant the last pass stopped holding.
26. **The twin and the contract.** The twin enforces the two active-session rules on insert (the unit's first), the
    version guard of the sessions and of the licence copy, the forward-only feed record and the claim of an event id, all
    rolled back with the unit of work, and it records the locking reads of each unit of work in the order they were made
    (`LockOrders`: a type's as rank 0, then the licence copy, the unit and the session). A test checks the locks of every
    command against the order of ADR 0004 and the model test checks every unit of work after every step. The contract adds
    the session repository (misses, round trip, version guard, the active lookups, the two rules and the unit's first,
    newest-first lists with a keyset that survives rows added between pages, the sweep's oldest-first list, the sites that
    have an active session, rollback), the licence copy and the feed record, and the processed events, each with racing
    writers: one winner per unit, one per associate, one per licence key, one claim of an event id, locked reads
    serialised and stale updates with one winner.

## Consequences

- The use cases are tested on the twin with example tests, a model-based property test against a plain reference that
  re-states the status table, the sign-on refusals and the licence copy, and a test that fails each port call in turn;
  the Postgres adapter is tested by the same contract, so a behaviour the twin has and the database lacks fails in the
  adapter's change.
- Idempotency of retried requests belongs to the HTTP adapter and is not part of the use cases. Each inspection and each
  availability command is a logically new command, so its key is minted per attempt and never derived from the unit
  (ADRs 0002 and 0003); the state is the backstop. A sign-on is addressed by state too: the associate already on the unit
  gets their session, and one who signed off and signs on again gets a new one.
- Submitting an inspection mints its id before the evaluation, so a refused submission burns an id. Ids are cheap and
  never reused, and a use case that minted them afterwards would have to evaluate twice. A sign-on decides first, so a
  refused one burns none.
- A unit in use leaves `IN_USE` by a sign-off, a forced end, taking it out of service or the defect report, and every one
  ends the session in the same unit of work; an inspection is not one of them.
- The sweep reads its candidates plain and checks them under the locks, so a pass that ends many sessions is many small
  units of work, never one long one; the price is a read per candidate.
- The licence of a session in progress is judged when the copy changes; a window that simply runs out is seen by no timer
  yet, so until that timer exists such a session ends at the cap or at the next change of the copy.
- A use case that reads two things plain (the type of a unit and its policy) can race a change of either; the answer is
  consistent with one of the two orders, and the unit lock keeps the unit itself consistent.
- Template versions and inspections are never deleted, so the tables only grow; retention is a later decision.

## Related

- [ADR 0002](./0002-equipment-model-and-status-machine.md): the status machine the unit commands follow.
- [ADR 0003](./0003-pre-use-inspection-and-freshness.md): the inspection, its evaluation and the order of its refusals.
- [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the lock order and the sessions that follow.
- [ADR 0005](./0005-site-policy-and-opt-in-enforcement.md): the policy the use cases read.
- [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md): what leaves through the outbox port.
