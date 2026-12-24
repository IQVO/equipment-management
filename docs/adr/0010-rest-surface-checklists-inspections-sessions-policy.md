# ADR 0010: The REST surface of checklists, inspections, sessions and the site policy

## Status

Accepted (2026-12-24).

## Context

[ADR 0009](./0009-rest-surface.md) built the REST framework (problem documents, the `Idempotency-Key` middleware with its
replay classes, keyset paging, `cmd/api` over Postgres) and exposed the equipment types and the availability of a unit. The
use cases of [ADR 0003](./0003-pre-use-inspection-and-freshness.md), [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md),
[ADR 0005](./0005-site-policy-and-opt-in-enforcement.md) and [ADR 0007](./0007-application-layer-and-ports.md) for the
checklists, the pre-use inspections, the sessions and the site policy had no route. This decision records the routes that
expose them, on the same framework, and the sweep loop that ends the sessions nobody signed off. It adds no event, no
Kafka consumer and no outbox, and no route that writes the licence copy (decision 10).

## Decision

1. **Routes.** One handler per use case, in the order of the spec:
   `PUT /equipment-checklist-templates/(template_id)/versions/(version)` (`PublishTemplate`),
   `GET /equipment-checklist-templates` (`ListTemplates`), `GET /equipment-checklist-templates/(template_id)`
   (`GetLatestTemplate`), `GET .../(template_id)/versions/(version)` (`GetTemplate`);
   `POST /sites/(site)/equipment-units/(code)/inspections` (`SubmitInspection`), `GET` of the same path (`ListInspections`),
   `GET /equipment-inspections/(id)` (`GetInspection`);
   `POST /sites/(site)/equipment-units/(code)/sessions` (`SignOn`), `POST /equipment-sessions/(id)/sign-offs` (`SignOff`),
   `GET /equipment-sessions/(id)` (`GetSession`), `GET /sites/(site)/equipment-sessions` (`ListSessions`);
   `GET|PUT /sites/(site)/equipment-policy` (`GetSitePolicy`, `ChangeSitePolicy`). Every `POST` and `PUT` requires an
   `Idempotency-Key` (ADR 0009, decision 5). Path parameters in parentheses here are the chi parameters of the router.
2. **Checklists are published, never edited.** A version is `PUT` at its own address, so a retry is the same request. A new
   version answers `201` with its `Location`; the same content under a published version answers `200` with the stored
   version and writes nothing (the stored `published_at` is kept); other content is `409 template-version-immutable`. A
   version above 1 needs its predecessor: `409 template-version-gap`. The version in the path is a whole number from 1 to
   2147483647 written in digits only (so one version has one spelling); anything else is `400 invalid-path-parameter`, which
   is also what a template id outside its shape gets. Publishing raises no event: nothing outside this context reads a
   checklist. The list answers one summary per template (the latest version, its title, its number of items, when it was
   published), never the items, so a page of 500 stays small; the items are read from the version.
3. **An inspection is codes only.** The body is `associate_id`, `template_version` (required: a missing one is `400`, not a
   stale version) and `answers`, an object of item code to `OK`, `DEFECT` or `NOT_APPLICABLE`. There is no member for a note
   or a photo, and a member the schema does not name is refused. A FAIL is a successful record: `201` with `result: FAIL`
   and the unit out of service (ADR 0003, decision 17), not a refusal; the answer carries what the inspection did to the
   unit (`unit_status`, `unit_version`) and, for a PASS, `valid_until`. The stored inspection read back later does not,
   because that is what the submission did, not part of the record. A unit in use is never inspected (ADR 0007, decision
   13): `409 unit-in-use`, and its operator reports a defect instead. The list of a unit is newest first.
4. **Sign-on answers `201` or `200` by state.** A new session is `201` with `Location` `/equipment-sessions/(id)`. The
   associate who is signed on to the unit already gets that session back, `200`, no `Location`, nothing written and no
   event, under any key: the state decides, so a retry under a lost key and a double tap are the same. A different associate
   on the unit is `409 unit-in-use` and the same associate on another unit `409 associate-already-signed-on`. The refusals
   of ADR 0004 keep their order. Every one of them is RETRYABLE (decision 8): each depends on state that moves, nothing
   commits on a refusal, and a stored refusal would keep refusing a sign-on that has since become legal. `inspection-required`
   carries the problem member `inspection_valid_until` when the unit has a pass that went stale, so the client can say until
   when the pass held.
5. **What a replay of a sign-on says.** A replay under the same key is byte-identical (ADR 0009, decision 5), so after the
   sign-off it still says `status: ACTIVE`, the truth when it was answered, and does not sign anyone on: a test pins that the
   associate has no active session afterwards and that the session at the `Location` reads `ENDED`. The client's cue to
   mint a new key is the sign-off it saw, not the replay: a deterministic key must embed the sign-on episode (the number of
   that pair's earlier sessions the client has seen), and a key per attempt kept in the client's outbox until a final
   answer needs no rule. The alternative, a replay that rereads the session, would break the byte-identical guarantee
   every other route has.
6. **Sign-off is idempotent by state.** `POST /equipment-sessions/(id)/sign-offs` takes an optional body with
   `reason_code`, `OPERATOR` (the default) or `SUPERVISOR`; the other reasons are the system's own and are
   `422 invalid-reason-code`. A session that has ended already (by this person, by a forced end that raced them, by the sweep)
   is answered `200` as it is stored, with its first reason and no event, whatever the body says and under any key: a state
   that cannot be undone is not a conflict, and a forced end racing an operator must not answer `409`. The addressing by
   session id means two sign-offs cannot collide with a sign-on.
7. **Sessions and their list.** `GET /sites/(site)/equipment-sessions` takes `status` (`ACTIVE` or `ENDED`), `associate_id`,
   `unit_code`, `limit` and `cursor`; the floor client asks what it is signed on to with `associate_id` and
   `status=ACTIVE`. A value of a filter that is no such thing is `400 invalid-query-parameter` (a status that does not
   exist, `400 invalid-query`); a `unit_code` nobody registered is `404 not-found`. A session snapshots the type's
   capabilities and the two limits a consumer needs (`max_load_kg`, `positions`); the lift height stays with the type.
   An id in a path that is not an id of ours names nothing and is `404 not-found`, as the use case says.
8. **Replay class of every refusal.** FINAL (stored 24 hours, replayed): `template-version-immutable`, `invalid-template`,
   `required-item-unanswered`, `unknown-item`, `not-applicable-not-allowed`, `invalid-answer`, `invalid-associate-id`,
   `invalid-inspection`, `invalid-station-id`, `invalid-reason-code`, `invalid-policy`. They are a function of the request
   and of state that only moves one way (a published version never changes). RETRYABLE (not stored, the key is
   released): `template-version-gap` (the predecessor may be published next), `inspection-not-required`,
   `unit-out-of-service`, `unit-in-use`, `unit-not-available`, `template-version-stale` (the type moves to another
   version), `inspection-required`, `associate-already-signed-on`, `licence-missing`, `licence-expired`,
   `licence-not-yet-valid`, `licence-feed-not-live` (the feed may start), and `concurrent-update`. No refusal is OUTCOME: no
   command commits state and then refuses. A test pins the table and a second one pins each class to the use cases' own.
9. **Keyset paging.** Every list answers `{items, nextCursor}` and pages with `limit` (1 to 500, default 100) and an opaque
   `cursor` this service mints. The position is the sort key of the last row, never an offset: the checklists by template id,
   the inspections of a unit by recording instant and id, newest first, the sessions of a site by start and id, newest
   first. A row inserted behind the cursor is not seen on a later page and one ahead is, with no duplicate and no skip;
   the ties of an instant are broken by the id. A cursor this service did not make is `400 invalid-query`. Each listing is
   served by an index in its sort order with no sort of the table (a plan test, ADR 0008).
10. **There is no licence endpoint.** The licence copy is event-fed (ADR 0006) and its consumer is blocked on the producer's
    published contract, so a route that wrote it would be a second, unreviewed way in for the one fact the sign-on trusts. The
    use cases that apply a grant or a revoke exist and are driven by tests and scenarios, not by HTTP. The guard that
    protects a site from locking its trucks by configuration stays: `PUT /sites/(site)/equipment-policy` with
    `licence_check` true is `409 licence-feed-not-live` (RETRYABLE) until the feed has delivered once, through the
    application layer, not the adapter.
11. **The site policy is replaced as a whole.** `PUT` carries all five members (`licence_check`, `pre_use_gate`,
    `inspection_validity_hours`, `session_max_hours`, `version`); one that is left out is `400`, so a switch that is missing
    is never read as off. The version is the one the caller read, 0 for a site that stored none; another stored version is
    `409 concurrent-update`, checked first. Hours outside 1 to 24 are `422 invalid-policy`. Settings equal to the stored
    ones change nothing and keep the version. A site with no policy reads the default and enforces nothing: the legacy
    behaviour is a test (`TestASiteWithNoPolicySignsOnWithoutInspectionOrLicence`, and a scenario over Postgres). The policy
    is not published.
12. **A defect report on a unit that is not in use is `409 illegal-transition`.** The design named it `unit-not-in-use`.
    The use case answers the unit's own refusal (ADR 0002), RETRYABLE (the unit may be signed on to later), and a new slug
    would be a second spelling for the same state machine refusal that the other commands of a unit already use. The code's
    behaviour is kept, a test and a scenario pin it, and now that the in-use path is reachable over HTTP both are driven
    there: a defect report on a unit in use is `200`, the unit is out of service with `DEFECT_REPORTED` and its session
    ended with `UNIT_OUT_OF_SERVICE` in the same unit of work.
13. **The sweep loop.** `cmd/api` runs `SweepSessions` every `SESSION_SWEEP_INTERVAL` (default `1m`, from `10s` to `1h`,
    a boot error naming the variable otherwise), at most 100 sessions per pass, in the same lifecycle as the purge loop: it
    starts with the process, passes at once, outlives the shutdown context, stops after the pass in flight and is drained
    before the pool closes. It is the same `housekeeping.SessionSweeper` the scenarios run, so a test drives the entry point
    and not a copy. Every replica may run it: each candidate is ended in a unit of work that locks the unit and the session
    and checks that the session is still active and still due (ADR 0004). A pass reports counters
    (`equipment_management_session_sweep_ended_total` and `..._failed_total`) and a gauge of the active sessions after it
    (`equipment_management_sessions_active`). The worst lag of an end by the cap is the interval plus the relay of the later
    events change. The timer for a licence that runs out mid-session is not built (ADR 0007, decision 24).
14. **The contract gate and its widenings.** Every operation is in `apis/openapi.yaml` with its examples; request schemas say
    `additionalProperties: false`, matching the strict reader. A body field with a rule a schema cannot say portably (an
    associate id of 1 to 64 BYTES of valid UTF-8 without a control character, the domain rules of a checklist, the answers
    against the version a type pins) can be refused with `422` for a schema-valid body, so `submitInspection`, `signOn`,
    `publishTemplate` and `changeSitePolicy` widen the positive-data check by `422` only, each with its reason in
    `schemathesis.toml`. The `422` widening on the type operations is narrowed to what is still true now that templates can be
    published: a pin that names no published version.

## Consequences

- A route without an operation, an operation without a route, a slug the spec never names and a status the router answers
  that its operation does not declare each fail a test; the two slugs no route can answer yet (`no-active-session`,
  `invalid-licence-event`) are the only ones left on the list that can only shrink.
- The inspection result is applied to the unit in the inspection's own transaction, so a replay of an inspection under its
  key, after the unit moved on, answers the stored result and changes nothing.
- A client that mints one key per inspection and per sign-on attempt never sees a stale answer; one that derives a key from
  the unit and the shift gets the first answer for 24 hours. The spec says so on both operations.
- The sign-on replay says `ACTIVE` after a sign-off (decision 5); a client that wants the present reads the session.
- A checklist cannot be fixed in place: a mistake is a new version, and a type that pins the old one is redefined.
- No event is published for a checklist, an inspection, a session or a policy until the events change; `unpublishedEvents`
  (ADR 0009, decision 9) still drops them.

## Related

- [ADR 0003](./0003-pre-use-inspection-and-freshness.md), [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md),
  [ADR 0005](./0005-site-policy-and-opt-in-enforcement.md), [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md),
  [ADR 0007](./0007-application-layer-and-ports.md), [ADR 0008](./0008-postgres-persistence.md), [ADR 0009](./0009-rest-surface.md).
