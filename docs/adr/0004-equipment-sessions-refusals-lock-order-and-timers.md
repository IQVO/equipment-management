# ADR 0004: Equipment sessions: sign-on refusals, lock order and timers

## Status

Accepted (2026-12-22).

## Context

ADR 0001 makes a session its own aggregate and the unit its lock (decision 3), and makes every unit event say where
the unit ended up (decision 4). ADR 0002 defines the unit and the status machine and leaves the rows that belong to
the session for later. This decision defines the session: when an associate may sign on, what ends a session, in
which order the things that can refuse a sign-on are tried, which rows are locked in which order, and which timers
exist. A session is the fact a station's effective capabilities follow, so it has to be exact: at most one associate
per unit, at most one unit per associate, and no unit out of service with a session still open.

## Decision

### The session

1. **Shape.** A `Session` has a UUID v7 id, the unit id, site, unit code and type code, the opaque associate id, an
   optional station id, the grants of the type at sign-on, an optional snapshot of the type's limits (positions and
   maximum load), a status `ACTIVE` or `ENDED`, the start, and once ended the end and a reason. Its version is 1
   while active and 2 once ended.
2. **The associate id is the station occupant.** `associate_id` is the id of whoever occupies the station the
   sign-on names, the same opaque id workforce uses. The station id is optional and is kept as given (1 to 64 bytes,
   trimmed); this context never checks it against another.
3. **The grants are a snapshot.** The session carries the grants the type had when the associate signed on,
   including `equip:<type code>`, and the limits the same way. Redefining the type later changes no session.
4. **Ended exactly once, then immutable.** An ended session has an end that is not before the start and one reason
   from a closed set; an active one has neither. Ending a session that has ended answers "nothing changed", keeps the
   original end and reason, and raises nothing, so a forced end that races the operator is not an error.
5. **Reasons are closed codes:** `OPERATOR`, `SUPERVISOR` (the only two a person may name), `SESSION_EXPIRED`,
   `LICENCE_REVOKED`, `LICENCE_EXPIRED`, `UNIT_OUT_OF_SERVICE` (set by the system). No free text. The status of the
   unit after the end follows from the reason: `OUT_OF_SERVICE` for `UNIT_OUT_OF_SERVICE`, `AVAILABLE` for the rest.
6. **A session is active exactly while its unit is in use.** The domain keeps the two in step: sign-on puts the unit
   in use, sign-off makes it available, and a unit in use goes out of service only through a command that ends its
   session first, in the same step (decision 12). Two uniqueness rules back this and the database repeats them as
   partial unique indexes on active sessions: one active session per unit and one per associate.

### The sign-on refusals, in a fixed order

7. **The first condition that holds decides.** The order is part of the contract so that a refusal is
   deterministic and testable; a property test checks it against this table written out again.

| # | Condition | Refusal (intended problem slug) |
|---|---|---|
| 0 | the unit does not exist | `ErrUnitNotFound` (`not-found`) |
| 1 | the unit is out of service | `ErrUnitOutOfService` (`unit-out-of-service`) |
| 2 | the unit is in use by another associate | `ErrUnitInUse` (`unit-in-use`) |
| 2' | the unit is in use by this associate | not a refusal: the existing session is the answer, with no event, under any key |
| 3 | the unit is charging | `ErrUnitNotAvailable` (`unit-not-available`) |
| 4 | the unit awaits its first pass and the site's pre-use gate is on | `ErrInspectionRequired` (`inspection-required`) |
| 5 | the associate is signed on to another unit | `ErrAssociateAlreadySignedOn` (`associate-already-signed-on`) |
| 6 | the site checks licences, the type names one and the copy says it is not valid | `ErrLicenceMissing`, `ErrLicenceExpired` or `ErrLicenceNotYetValid` |
| 7 | the site's gate is on, the type requires a check and the unit has no fresh pass | `ErrInspectionRequired` (`inspection-required`), carrying until when the last pass held, if there is one |
| 8 | a unique index refuses the insert because of a race | the store reports which rule broke and the application answers row 2 or row 5 |

   Malformed input (an associate or station that is not a valid opaque id, a session id that is not a UUID v7) is
   refused before any of these, as request validation. Every refusal is retryable: each depends on state that can
   change, and nothing commits on a refusal, so there is no stored refusal and no outcome to replay. A count of
   refusals by kind is a metric, not an event.
8. **Facts that contradict each other are not a refusal.** A unit in use with no active session, a session of
   another unit, a licence of another associate or qualification, a policy of another site: the decision returns
   `ErrInconsistentFacts` and changes nothing. It is a bug or a stale read, never a business answer.
9. **The decision is a pure function of facts and the time.** The caller reads the unit, its type, the site's policy,
   the active session on the unit, the associate's active session and the associate's licence copy (the last only
   when the policy checks licences and the type names one) and passes them in. `Decide` returns whether the
   sign-on is allowed and whether the licence and the inspection were checked; `SignOn` does that and then starts the
   session and puts the unit in use, raising `SignedOn` and the unit's availability change.
10. **Freshness is judged here, at sign-on.** A pass is fresh strictly before its instant plus the site's validity
    in hours; at the limit it is stale. The rule is the inspection package's (`inspection.Fresh`), which this decision
    calls, so there is one rule. A type that names no licence and a type that does not
    require a check are never held to rows 6 and 7.

### Ending a session

11. **Sign-off** ends the session for any reason but `UNIT_OUT_OF_SERVICE` and makes the unit available. The unit keeps
    its last pass: signing off does not void a pass. The same sign-off, repeated, changes nothing.
12. **A unit in use leaves service through the session.** Taking a unit out of service (for a reason a person may
    name) and reporting a defect (reason `DEFECT_REPORTED`) are transitions of the unit that were refused while the
    unit was in use (ADR 0002 decision 14); they are allowed now, and the session package performs them: the active
    session ends with `UNIT_OUT_OF_SERVICE` and the unit leaves service in one step. Every check that can fail is
    made before either changes. These are the only transitions this decision adds to ADR 0002 (sign-on, sign-off,
    defect report, out of service from in use); every other command from every other status stays an illegal
    transition.
13. **Why the licence reasons exist.** A revoked or missing licence, and an expired one, end a session in progress;
    the application, not this model, notices (a revoke event, a timer). `ReasonForLicence` maps the verdict to the
    reason so the rule lives in one place: expired is `LICENCE_EXPIRED`; missing, revoked and not yet valid are
    `LICENCE_REVOKED`. `LicenceEnds` adds the conditions under which a session in progress ends for it: the site checks
    licences and the type names the qualification the copy is about.

### Events

14. **`SignedOn`** carries the session id, the unit id (the key), site, unit code, type code, `associate_id`, the
    optional station id, the grants (always holding `equip:<type code>`), the optional limits snapshot, the start,
    whether the licence and the inspection were checked, the unit status after (`IN_USE`) and the version.
    **`SignedOff`** carries the same identity, the end, the reason code, the unit status after and the version. A
    consumer follows the unit id and keeps the highest version, as ADR 0001 decision 4 says; the optional fields are
    omitted when absent.
15. **Every way out of `IN_USE` is a fact.** Operator and supervisor sign-off, the session cap, a licence revoked or
    expired, and the unit going out of service each raise `SignedOff` with the reason and the unit's availability
    change in the same transaction as the end. A person relies on `IN_USE`; nothing undoes it silently.

### Lock order

16. **One global order: licence-copy row, then unit, then session.** Rows of equal rank are taken in ascending id.
    Sign-on locks the licence row of the associate and the type's qualification for share (only when the policy
    checks licences), then the unit for update; the unique indexes police the session insert. Sign-off, forced end and
    the sweep lock the unit first, then the session, and read the session's status again under the lock. Applying a
    revoked licence locks the licence row, then, for each active session of that associate whose type uses that
    qualification, the unit, then the session. The share lock at sign-on closes a race: without it a revoke could
    commit between the sign-on's licence read and its commit, scan sessions, miss the uncommitted one and leave a
    revoked associate signed on. This ADR states the order; the persistence work implements it and a test runs every
    pair of commands concurrently against a real database.

### Timers and idempotency

17. **Two timers, both a sweep with a per-candidate unit of work.** The session cap: a session is due when it started
    at least the site's cap ago (default 12 hours, 1 to 24; a forgotten sign-off would otherwise hold the unit for
    ever, since a unit has one associate). Licence expiry while signed on, only when the site checks licences: expiry
    has no event, so only a timer sees it. The sweep takes a bounded number of candidates a pass, re-reads each
    under the lock and ends it only if it is still active and still due, so a second replica finds it ended and does
    nothing. The worst-case lag for these two causes is the sweep interval plus the relay interval, 60.5 seconds at the
    defaults; every other cause publishes in the request transaction, so its lag is the relay interval.
18. **The consumers' lease timers.** This context keeps no timer that reaches into a consumer's leases. The consumer
    that releases leases on a sign-off must make the release idempotent with its own lease expiry (the first wins, the
    other does nothing), and a task waiting for equipment must not hold a lease shorter than the worst-case lag in
    decision 17.
19. **Stall signals.** A gauge of active sessions past their cap (expected 0) and the outbox gauges. A stalled licence
    feed is a gauge of the age of the last applied event, not a fact.
20. **Idempotency keys.** The same associate signs on to the same unit many times a day. A stored success replays for
    24 hours, so a client that derives its key from the associate and the unit gets the old session back after it
    signed off. Rules: the client mints one key per sign-on attempt and keeps it until a final answer; a deterministic
    key must carry the sign-on episode (how many earlier sessions of that pair it has seen); a replayed response with
    `ENDED` is the client's cue to mint a new key; and the state is the backstop, because with the associate not signed
    on a new key signs on again. Sign-off is addressed by session id, so it cannot collide. A replay after sign-off
    returns the ended session and must not sign on.

## Consequences

- The sign-on is a function of facts the application reads; its tests need no database, and the refusal order is
  one table in one place that a property test pins.
- Taking a unit out of service while it is in use, and the defect report, now exist on the unit; callers must go
  through the session package's commands, or a session is left open on a unit that is out of service.
- The freshness rule lives in the inspection package only; the boundary is tested there and at sign-on.
- A sign-on from a unit awaiting its first pass is possible only while the gate is off; with the gate on the unit
  must be inspected first. Row 4 and row 7 give the same refusal for different states.
- A long shift ends at the cap and the associate signs on again, which needs a fresh pass when the cap is longer than
  the validity. A site may raise the cap to 24 hours.
- The refusal slugs in the table are intended; the REST surface decides them.

## Related

- [ADR 0001](./0001-equipment-management-bounded-context.md): the session as an aggregate and the unit as its lock.
- [ADR 0002](./0002-equipment-model-and-status-machine.md): the status machine this decision completes.
- [ADR 0005](./0005-site-policy-and-opt-in-enforcement.md): the switches that rows 4, 6 and 7 read.
