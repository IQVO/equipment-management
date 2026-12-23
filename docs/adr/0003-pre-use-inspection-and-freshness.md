# ADR 0003: Pre-use inspection: versioned checklists, answer codes and freshness

## Status

Accepted (2026-12-22).

## Context

ADR 0001 decides that an inspection is a record and never an open state (decision 2) and that freshness is a number
of hours from the last pass, judged at sign-on only (decision 5). ADR 0002 gives a unit a `last_pass_at` and an
`AWAITING_INSPECTION` status and lists the transitions an inspection owns, which a unit refuses until the inspection
exists. This ADR is the model of the inspection itself: the checklist an inspector answers, what an answer is, how
the answers become PASS or FAIL, what is stored, and when a pass stops covering a sign-on.

The versioned, immutable template with a published-once rule is the shape the yard-management context uses for
compliance inspections of a trailer (its ADR 0015). Three things there do not fit a truck: an inspection that is
opened and completed item by item (a walk-around of a trailer can be left open; a pre-use check of a truck that
nobody finishes would be a state with no owner), a free-text note and evidence references on each item (this context
holds no free text and no photo), and a hold ranking on the trailer. They are not copied.

The rule behind freshness is OSHA 29 CFR 1910.178(q)(7): a powered industrial truck is examined before it is placed
in service, at least daily and after each shift on a round-the-clock basis, and is not placed in service while a
condition adversely affects its safety.

## Decision

The model is the pure-Go package `internal/domain/inspection`. It depends on `shared` and `equipment` and on nothing
outside the domain.

### The checklist template

1. **Identity and versions.** A template version is keyed by `(template id, version)`. The id has the shape of a type
   code, `^[a-z0-9][a-z0-9-]{0,39}$`. The version is a whole number of 1 or more. Publishing a version above 1 needs
   the version before it to be published (`ErrTemplateVersionGap`); the template cannot know, so the caller says
   whether it is.
2. **Content.** A title of 1 to 80 characters and 1 to 60 items. Each item has a code (`^[a-z0-9][a-z0-9-]{0,39}$`,
   unique within the template), a text of 1 to 200 characters, `required` and `allow_not_applicable`. Titles and
   texts are trimmed, valid UTF-8, with no control character, counted in characters. The text is the author's
   wording and is never operator input. The items keep the author's order.
3. **Immutable once published.** A published `(id, version)` never changes; a change is a new version. Publishing
   the same title and the same items in the same order again is a repeat and stores nothing; publishing other
   content under it is `ErrTemplateVersionImmutable`. The publication instant is not content, so a republication
   later is still a repeat. The domain decides this in `Template.Reconcile`, given the stored version or none.
4. **No template ships with the service.** Nobody has retrieved the item wording of a published truck checklist
   from its source here, and inventing one would put a made-up safety list in a safety record. Tests publish their
   own template; the first real one is a data change made after someone has read the source.

### Answers and the result

5. **An answer is a code.** The closed set is `OK`, `DEFECT` and `NOT_APPLICABLE`, accepted exactly as written, in
   upper case, with nothing around it. There is no note, no free text, no photo and no evidence reference anywhere
   in an inspection, which is rule 1 of ADR 0001; a test pins the exact field set of the stored record, so adding a
   field is a decision made on purpose.
6. **Submitted whole.** All answers arrive in one submission and the result is computed by it. There is no open
   inspection, no item-by-item recording and no completion step, so nothing can be left half done.
7. **`Evaluate`.** A pure function of a template and a set of answers. The result is `FAIL` when any required item
   is answered `DEFECT` and `PASS` otherwise. It refuses, with the first of these that applies: an answer that is not
   a code (`ErrInvalidAnswer`); a required item with no answer (`ErrRequiredItemUnanswered`); an answer to an item
   the template does not list (`ErrUnknownItem`); `NOT_APPLICABLE` on an item that does not allow it
   (`ErrNotApplicableNotAllowed`). `NOT_APPLICABLE` is allowed or not per item, for optional items as well as required
   ones. The error names the offending item: the first unanswered required item in the template's order, otherwise
   the lowest code of the kind. Each refusal is a function of the request and an immutable version, so retrying
   cannot change it.
8. **Optional defects are advisory.** An optional item answered `DEFECT` is recorded, returned as an advisory item
   and never fails the inspection. The failed items (required, `DEFECT`) and the advisory items are returned sorted
   by code.
9. **The record.** A `PreUseInspection` holds its id (UUID v7), the unit id, the site, the template id and version,
   the associate who inspected (an opaque id), the answers, the result, the failed and advisory item codes and the
   instant, in UTC. It is immutable and append-only: it has no command, its accessors return copies, and its
   snapshot is rebuilt with every invariant re-checked, including that the result and the two item lists agree with
   the answers. The inspector is evidence only; the pass belongs to the unit (decision 12). A failing inspection is
   a successful record whose result is `FAIL`, not an error.

### Freshness

10. **A window of hours.** A site sets 1 to 24 hours, default 8: a conservative reading of "after each shift" for a
    round-the-clock site, where a site with one daily shift sets 24, the "at least daily" floor. The constants are
    `MinValidityHours`, `MaxValidityHours` and `DefaultValidityHours`; where the site's value is kept is a later
    decision.
11. **`Fresh`.** `Fresh(lastPassAt, now, validityHours)` is true when there is a pass and `now` is strictly before
    the pass plus the window: a sign-on exactly at the limit is stale. A unit with no pass is not fresh. A window
    outside 1 to 24 hours is not fresh either: a bad setting refuses a sign-on rather than admits one. It is judged
    at sign-on only; a session that outlives its pass is not ended by it, because the lapse is not a change of state
    that a person must be told about mid-task and the session cap bounds it. `last_pass_at` is cleared whenever a
    unit goes out of service (ADR 0002 decision 11), so a repair always needs a new pass even when the old one is
    inside the window. `ValidUntil` gives the end of the window.
12. **A pass belongs to the unit.** A pass by one associate covers another associate who signs on to the same unit,
    because the regulation has the truck examined, not the driver.
13. **No shift calendar is read.** workforce-scheduling is not called (ADR 0001 rule 2) and its shifts are not
    copied: that would tie the first inspection to a shift key that does not exist yet. A site that later wants
    "since the shift started" adds a window mode fed by a local copy of the shifts; the default stays hours.

### The event

14. **`PreUseInspectionRecorded`.** A value built by `PreUseInspection.Recorded` from the unit as it is after the
    result was applied (code, type, status, version) and the site's window. It carries the inspection id, the unit
    id, site, unit code, type code, template id and version, associate, result, the instant, the unit's status and
    the unit's version after the command; the failed item codes only on `FAIL` and `valid_until` only on `PASS`.
    Like every unit event (ADR 0001 decision 4) it says where the unit ended up, and it carries the same version and
    status as the availability change raised by the same command, so a consumer keeping the highest version treats
    the pair as one fact. The event refuses a unit state that does not follow from the result: a `PASS` leaves the
    unit `AVAILABLE` and a `FAIL` leaves it `OUT_OF_SERVICE` (`ErrInvalidUnitState`); the window must be 1 to 24
    hours (`ErrInvalidValidity`). `valid_until` is informational: it uses the window at the time of recording and
    freshness is judged again at every sign-on.

### Load rules

15. **No timer.** Freshness is computed, never scheduled, and no fact says a pass has lapsed or a unit is overdue for
    inspection. The unit count by status is the gauge for whoever watches the floor. This is accepted, as in ADR
    0002 decision 19.
16. **One idempotency key per submission.** Each inspection is a logically new command. A caller that derives its
    key from the unit and the shift would, after a repair, have the old `FAIL` replayed for the length of the
    producer's replay window; the key is minted when the checklist screen opens. The state is the backstop: after a
    repair the unit has no pass, so sign-on says an inspection is required, and a replay never touches the unit.
17. **A `FAIL` undoes a state a person relies on.** It takes an `AVAILABLE` unit out of service, so the inspection
    record, the unit change and the availability change are published together; a `PASS` that changes nothing about
    availability raises only the inspection event. A `FAIL` takes the unit out of service whatever the site's policy
    (ADR 0001 decision 6): a recorded safety finding is never ignored.

## Consequences

- The inspection model is complete and tested on its own. The unit's inspection rows in the table of ADR 0002 (a
  `PASS` sets `last_pass_at` and moves `AWAITING_INSPECTION` to `AVAILABLE`; a `FAIL` goes out of service for
  `FAILED_INSPECTION`) are still refused by the unit as illegal transitions; they arrive with the use case that
  applies a result to a unit, which also checks the preconditions that need the unit and the type (the type
  requires a check, the unit is not in use, charging or out of service, the version of the pinned checklist is
  current).
- Storage, the REST routes and the event encoding follow. The template and inspection snapshots are the shape the
  persistence stores; the inspection's table has no update.
- A retired or wrong checklist is replaced by a new version and the type is redefined to pin it; an inspection
  records the version it was answered against, so an old record stays meaningful.
- Optional items can fail nothing, so an author who wants an item to matter makes it required.
- A site cannot set a window shorter than an hour or longer than a day.

## Alternatives rejected

- Record the inspection item by item and complete it later, as a trailer inspection does: a half-answered record can
  stay open for ever and the unit would wait on it.
- A note and photo references per item: they turn a code-only record into free text and personal data, against rule 1
  of ADR 0001, and nothing would read them.
- Freshness from the shift calendar: it needs a synchronous call or a copy of another context's calendar, and the
  copy has no key to join on yet.
- A scheduled "inspection overdue" fact: it would be a timer with no one to act on it, and a lapsed pass undoes
  nothing a person relies on.
- Ship a first checklist with the service: see decision 4.

## Related

- [ADR 0001](./0001-equipment-management-bounded-context.md): decisions 2, 5 and 6 and rule 1.
- [ADR 0002](./0002-equipment-model-and-status-machine.md): `last_pass_at`, `AWAITING_INSPECTION`, the transition
  table and the out-of-service reasons.
