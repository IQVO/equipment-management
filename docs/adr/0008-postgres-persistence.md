# ADR 0008: Postgres persistence

## Status

Accepted (2026-12-24).

## Context

[ADR 0007](./0007-application-layer-and-ports.md) defines the ports, the unit of work and the repository contract an
adapter owes the use cases, and says the contract runs against the twin and, in the next change, against a real
database. [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md) fixes the order in which a command
may take row locks and says the persistence work implements it and tests every pair of commands against a real
database. This decision records how the Postgres adapter does both. It adds no HTTP surface, no outbox and no consumer:
the event sink stays a port, and the tests record events in a table the test creates, not in the schema.

## Decision

### The schema

1. **Nine tables in three migrations.** `0001_equipment` holds `equipment_types` and `equipment_units`. `0002_inspections`
   holds `checklist_templates` and `inspections` and adds `last_pass_at` to the units. `0003_sessions_policy_licence`
   holds `site_policies`, `equipment_sessions`, `licence_standings`, `licence_feed_state` and `processed_events`. A row
   holds a whole snapshot of its aggregate, so a restore re-checks every invariant of the domain. The ids and codes are
   opaque tokens; no column holds a person's name, a note or a photo (a test lists the columns whose names look like
   one and fails on a new one). The one `name` column is the label of a kind of equipment.
2. **Bytewise keys.** Every text column that is a key, a code or an id has the `C` collation, so `ORDER BY code`, the
   keyset comparisons and the unique keys behave as the twin does with Go strings (ADR 0007 decision 16). A test pins
   the collation of each such column.
3. **Where the snapshot is not a column.** The capabilities of a type and of a session are `text[]`, the failed and
   advisory item codes of an inspection are `text[]`, and the items of a checklist version and the answers of an
   inspection are `jsonb` (an array in the author's order, an object of item code to answer code). An absent optional
   value is an empty string, a zero or a `NULL`: limits and the licence of a type are zero and empty when absent, the
   unit's out-of-service instant and last pass, the end of a session and the window of a licence are `NULL`.
4. **Instants are `timestamptz`, read back in UTC.** pgx reads a `timestamptz` in the zone of the process, so every
   instant passes through `UTC()` on the way out; the adapter sets no time zone on the session and binds every instant as
   a typed parameter, and the whole contract runs again on connections set to `Asia/Tokyo` and the `SQL,DMY` date style.
   The column keeps microseconds and the domain does not truncate, so an instant with nanoseconds comes back truncated:
   the system clock the binary wires later must hand out whole microseconds, or an aggregate and its stored copy differ
   in the last digits. A test pins the truncation and the zone.
5. **The database refuses what the domain refuses cheaply.** `CHECK` constraints mirror the closed sets (class, status,
   out-of-service reason, session status and reason, inspection result), `version >= 1`, the non-negative limits, the
   pairs that hold or are absent together (a checklist id and its version; the out-of-service reason and instant exactly
   while the unit is out of service; the end and the reason of a session exactly when it ended, never before it started;
   a failed item exactly when an inspection failed; a revoked licence and no window), a powered truck that requires a
   check and names a qualification, a pass that is not held while the unit awaits one or is out of service, and the policy's
   hours (1 to 24). A test inserts a violating row for each and checks the SQLSTATE, and inserts the valid rows the cases
   are built from. Everything else (a code that is not a code, an id that is not a UUID, items that are not items) is the
   domain's restore, which turns the row into that package's `ErrInvalidSnapshot` wrapped with the key; a test reads
   corrupt rows through every read path and none panics or hands out a half-restored aggregate.
6. **No foreign keys.** Each aggregate is saved on its own, the order of the locks is a rule of this ADR, and a foreign
   key takes a share lock on the parent row on insert, a lock this ADR does not list. The twin has none either, and the
   contract saves units whose type was never stored.
7. **Records are append-only.** A checklist version and an inspection are never updated or deleted: the adapter has no
   such statement, and a trigger of each table (`forbid_row_change`) refuses one from anyone else (SQLSTATE `23001`). Types,
   units, sessions, policies and licences change by version.

### The version guard

8. **Save with expected version 0 inserts, otherwise it updates at the version.** An insert is `INSERT ... ON CONFLICT
   DO NOTHING` and zero rows means a conflict; an update is `UPDATE ... WHERE <key> AND version = <expected>` and zero
   rows means the row is missing or has moved on. Both are `repository.ErrConcurrentUpdate`, with the exceptions of
   decisions 9 and 10. The new version is the aggregate's own, never computed by the store; the licence's is the producer's.
   A writer that races for a key waits for the first to commit (a unique index holds the second insert until then) and
   gets the refusal; a command that read, decided and saved at the version it read cannot overwrite a later one.
9. **The natural key of a unit.** `UNIQUE (site, code)` backs the lookup the use cases do first and is held for ever. An
   insert that does nothing is told apart by reading back whether the id exists: the id is `ErrConcurrentUpdate`, only the
   key is `ErrUnitAlreadyRegistered`, the order the twin answers in, whichever index the database checked first. An update
   that moves a unit onto the key of another is `ErrUnitAlreadyRegistered` too.
10. **The two rules of the sessions.** Two partial unique indexes on `WHERE status = 'ACTIVE'` police the sign-on: one
    active session per unit and one per associate. An ACTIVE insert that does nothing is read back in a fixed order: the id
    that exists is `ErrConcurrentUpdate`, then the unit's active session is `ErrUnitHasActiveSession`, then the associate's is
    `ErrAssociateHasActiveSession`. When both rules are broken the unit's is reported, as the twin does and as the use case
    needs: it answers `unit-in-use` before `associate-already-signed-on`. If the row that blocked the insert is gone by the
    time it is read back (it rolled back or ended), the answer is `ErrConcurrentUpdate`, which the caller may retry.

### The unit of work

11. **One transaction, joined when nested.** `Do` begins a transaction at the database's default isolation, `READ
    COMMITTED`, and carries it in the context (package `pgtx`). A nested call joins it: the outermost owns the commit and
    the rollback. It commits when the function returns nil and rolls back when it returns an error (returned unchanged) or
    panics (the panic goes on). The rollback runs on a context that outlives the request, with a deadline of its own
    (`RollbackTimeout`, five seconds). A repository used outside a unit of work runs each statement on its own. A joined unit
    has no savepoint: an outer function that swallows an inner failure commits the inner writes, as the twin does, and a
    swallowed database error aborts the transaction so the commit fails. The design relies on `READ COMMITTED` plus row
    locks; a role that ran `SERIALIZABLE` would turn some waits into SQLSTATE `40001`, which the REST change maps to a
    retryable answer with `40P01` (deadlock) and `57014` (a statement that waited out its timeout).
12. **Ten connections, a ten second statement timeout.** A sign-on, a sign-off and the sweep hold a connection for the
    length of their unit of work, including the time they wait for a row lock; the pool is twice the fleet's usual five. The
    statement timeout is set on every connection and bounds a lock wait, so a unit of work that was held far longer than a
    command ever should be fails instead of piling up. A test shows a `pg_sleep` cancelled with `57014` after about ten
    seconds.

### The lock order

13. **The order and what takes which lock.** One global order, ADR 0004 decision 16: the licence copy row, then the unit,
    then the session, rows of one kind in ascending key; a type row is rank 0 and no command holds it with a later rank. The
    repository methods the use cases call take these locks and no others:

    | Command | Locks, in order |
    |---|---|
    | define and redefine a type | type for update |
    | register a unit | type for share, then the insert |
    | sign on | licence row for share (only when the site checks licences and the type names one), unit for update; the unique indexes police the session insert |
    | sign off, a forced end, the sweep (per candidate) | unit for update, session for update, the status read again under the lock |
    | take a unit in use out of service, report a defect | unit for update, session for update |
    | the other unit commands, an inspection | unit for update |
    | apply a grant or a revoke | licence row for update; when it ends a session: unit for update, session for update |

    A key with no row has nothing to lock: the first revoke or grant of a key inserts the row and a racing first writer is
    `ErrConcurrentUpdate`.
14. **The adapter enforces it.** The unit of work carries a record of the locks it took. A locking read refuses, before the
    statement runs, a rank below one it already holds, and, once it knows which row it locked (a unit is found by its code,
    a session by its unit), a key below the last one of its rank; the refusal is `postgres.ErrLockOrder`, the unit of work
    rolls back and nothing waits. A read of the same row twice is allowed, and outside a unit of work there is no record: a
    statement that locks on its own holds the row only until it ends. A command that took locks out of order is a bug caught
    in the test that runs it, not a deadlock found in production.
15. **The share lock on the licence row is what closes the revoke race.** Without it a revoke could commit between the
    sign-on's read of the licence and its commit, scan the sessions, miss the uncommitted one and leave a revoked
    associate signed on. With it the revoke's `FOR UPDATE` waits for the sign-on, then sees the session and ends it. A
    test holds a sign-on after its licence read, starts the revoke, sees it blocked on a lock in `pg_stat_activity`, lets the
    sign-on finish and checks the session ended `LICENCE_REVOKED`. A second test does the same for a defect report that
    arrives while a sign-off holds the unit. Another pins what each lock admits: share with share, nothing with update, and
    a plain read waits for nothing.
16. **Every pair of commands runs concurrently.** The use cases are run on this adapter against a seeded world (A-3 on a
    truck, a cart out of service, three licensed associates, a site that checks licences). For each of 276 pairs of 23
    commands (every command with every other and with itself) a serial run of each order gives the answers and the state,
    and then several rounds run the two at once. Each round must give an answer that is in the catalogue of refusals
    (a deadlock, a lock wait that timed out and a lock-order refusal surface as an unexpected error), a state and answers
    that equal those of one of the two serial orders, and a state that holds the invariants (a unit is in use exactly while
    it has an active session; no associate or unit has two; a revoked associate is not signed on to the type of that
    licence; no session is active on a unit out of service). A command that is refused "somebody else changed it" is retried
    as a client would. The named races are also tests: one associate signing on to eight units at once wins on exactly one
    and the rest are `associate-already-signed-on`; eight associates on one unit, one wins and the rest are `unit-in-use`.

### Listings, the feed and the processed events

17. **Keyset listings and their indexes.** Types, units and inspections list as ADR 0007 decision 16 says (code ascending;
    recording instant then id, descending), the sessions newest first by `(started_at, id)` and the sweep's candidates
    oldest first. Each statement is built from constant text with every value bound; the first page and a page after a
    position are two statements, so each is a plain comparison for the planner. The indexes: `(site, code)` (the natural
    key) for the units, `(type_code)` for "any unit of this type", `(unit_id, recorded_at DESC, id DESC)` for the
    inspections, `(site, started_at DESC, id DESC)` for the sessions, and on the active sessions only the two unique
    indexes and `(site, started_at, id)` for the sweep. A plan test fills the tables and shows that each listing is served
    by its index with no sort when the planner may not sort, and that the lookups use theirs. A listing of one site by
    type narrows with the type's index and a small sort when the planner finds that cheaper; that is allowed.
18. **The licence feed is one row.** `licence_feed_state` holds one row (`id = 1`), written by the first applied licence
    event and moved forward only (`UPDATE ... WHERE last_applied_at < new`); no row means the feed never delivered, which
    keeps the policy's licence check off (ADR 0005). Every applied event touches that row, so licence events are applied one
    after another; they are rare and the row is last in their lock order, so it cannot be part of a cycle.
19. **A processed event is an insert.** `Claim` is `INSERT ... ON CONFLICT DO NOTHING` and one row affected is the first
    claim; a second claimant waits for the first to commit and then inserts nothing, or inserts when the first rolled back.
    It commits or rolls back with the unit of work it is called in. The table has an index on `processed_at` for the
    retention purge, which is not here (retention is at least the outbox's, a decision for the change that adds the
    consumer).

### Migrations

20. **Embedded, additive, tested both ways.** The files are `migrations/NNNN_name.up.sql` and `.down.sql`, embedded in the
    binary (`go:embed`) so the image needs no files and the root filesystem stays read-only, and run through golang-migrate.
    A test pins that the names follow the pattern, the numbers have no gap and every number has both files. Nothing has been
    released, so these three files may still be edited in place; once one ships, every change is a new numbered pair and an
    existing one is never edited. Every down removes exactly what its up created (a test goes all the way down and finds no
    relation and no function left, then up again, and steps each migration down and up on its own without touching the
    earlier ones).
21. **Who runs them.** `MigrationsURL(databaseURL, migrationsDatabaseURL)` picks the direct URL for DDL when there is one
    (a transaction pooler cannot run it) and falls back to the database URL. The binary does not run the migrations yet: it
    reads no database URL until the REST change wires the pool, and that change decides whether they run at boot or in a
    job. The roles, their grants and the database itself belong to the deployment (one job per role, no SQL at database
    initialisation); the tables carry no schema name and follow the `search_path` of the role.

### Tests

22. **testcontainers only.** Every integration test boots Postgres 16 (`postgres:16-alpine`, the tag the fleet uses)
    through `internal/testing/pgtest`: one container per test binary, a template database with the migrations applied
    (twice, since a service runs them on every start), one clone per test. None reads `DATABASE_URL` and none skips when
    Docker is missing; they carry the `integration` build tag, so `make check` stays fast and `make integration` runs them.
    The repository contract runs whole against a fresh database per case, twice (default session and other session
    settings); a wrapper checks that every top-level unit ends its transaction, so a leak fails the test that caused it.

## Deliberately not here

- **The outbox table and the event encoding.** The sink is a port; the tests record events in a table the test creates.
- **The processed-event purge, the gauges and the sweep loop.** They need a binary.
- **The HTTP surface and the wiring in `cmd/api`.** `cmd/api` reads no database URL today, so there is no readiness check
  to extend; the REST change opens the pool behind `/readyz`.
- **A system clock and a UUID v7 generator.** The tests use the twin's fixed clock and sequence of ids.
- **Roles, grants, the chart.**

## Consequences

- A behaviour the twin has and the database lacks fails the contract here; the contract is the same code for both. Three
  rules the twin enforced by accident are now proven on a database: bytewise order (the `C` collation), the unit's rule
  before the associate's, and instants in UTC.
- Every command that changes a session locks its unit first, so the unit lock already serialises them; the session lock
  is a second line that ADR 0004 asks for and the pair test cannot tell apart from the unit lock alone. The share lock
  on the licence row and the unit lock are each seen to matter: taking either away fails the tests.
- The adapter's `ErrLockOrder` is a new error a use case could return if it ever took locks out of order; it is a server
  failure with no slug, found by the tests that run every command.
- A sign-on that loses a race for a unit or an associate is told so by the unique indexes, after waiting for the winner's
  commit; the wait counts against the statement timeout.
- The statement timeout and a deadlock are errors the use cases do not name. The REST change maps SQLSTATE `40P01`, `40001`
  and `57014` to a retryable answer and logs the rest.
- Template versions and inspections are never deleted and processed events are never purged yet, so the tables only grow.
- The listings that filter by a type, a status, an associate or a unit read the site's index range and filter it; a further
  index waits for a listing that is measured to need it.

## Related

- [ADR 0002](./0002-equipment-model-and-status-machine.md): the snapshots and the status machine the rows hold.
- [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md): the lock order this adapter enforces.
- [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md): the licence copy, the feed and the processed events.
- [ADR 0007](./0007-application-layer-and-ports.md): the ports, the unit of work and the repository contract.
