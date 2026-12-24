---
paths:
  - "internal/adapters/inbound/http/**"
  - "apis/openapi*.yaml"
  - "apis/openapi/**"
---

# REST API (inbound adapter)

Every route and the use case it runs, kept in sync with `apis/openapi.yaml` (`TestRoutesAndSpecAgree` fails when they
disagree; the `docs-api-drift` CI job fails if generated docs disagree with the spec). This file is documentation for an
agent, not generated: keep it accurate. The decisions are in `docs/adr/0009-rest-surface.md` (the framework, the types and the units) and
`docs/adr/0010-rest-surface-checklists-inspections-sessions-policy.md` (the rest).

- `POST /equipment-types` -> `DefineType` (201 + Location)
- `GET /equipment-types` -> `ListTypes` (`class`, `limit`, `cursor`)
- `GET /equipment-types/{code}` -> `GetType`
- `PUT /equipment-types/{code}` -> `RedefineType` (the body carries the `version` the caller read)
- `POST /sites/{site}/equipment-units` -> `RegisterUnit` (201 + Location)
- `GET /sites/{site}/equipment-units` -> `ListUnits` (`type`, `status`, `limit`, `cursor`)
- `GET /sites/{site}/equipment-units/{code}` -> `GetUnit`
- `POST .../{code}/out-of-service-periods` -> `TakeUnitOutOfService` (body: `reason`)
- `POST .../{code}/returns-to-service` -> `ReturnUnitToService`
- `POST .../{code}/defect-reports` -> `ReportDefect` (a unit in use ends its session in the same unit of work)
- `POST .../{code}/charging-starts` -> `StartCharging`
- `POST .../{code}/charging-ends` -> `EndCharging`
- `PUT /equipment-checklist-templates/{template_id}/versions/{version}` -> `PublishTemplate` (201 + Location for a new
  version, 200 for the same content again)
- `GET /equipment-checklist-templates` -> `ListTemplates` (the latest version of each, a summary; `limit`, `cursor`)
- `GET /equipment-checklist-templates/{template_id}` -> `GetLatestTemplate`; `GET .../versions/{version}` -> `GetTemplate`
- `POST /sites/{site}/equipment-units/{code}/inspections` -> `SubmitInspection` (201 + Location, also for a FAIL; the body
  is codes only)
- `GET /sites/{site}/equipment-units/{code}/inspections` -> `ListInspections` (newest first; `limit`, `cursor`)
- `GET /equipment-inspections/{id}` -> `GetInspection`
- `POST /sites/{site}/equipment-units/{code}/sessions` -> `SignOn` (201 + Location for a new session, 200 for the pair that
  is signed on already)
- `POST /equipment-sessions/{id}/sign-offs` -> `SignOff` (the body is optional; idempotent by state: an ended session is 200)
- `GET /equipment-sessions/{id}` -> `GetSession`
- `GET /sites/{site}/equipment-sessions` -> `ListSessions` (`status`, `associate_id`, `unit_code`, `limit`, `cursor`)
- `GET /sites/{site}/equipment-policy` -> `GetSitePolicy`; `PUT` -> `ChangeSitePolicy` (all members required, the `version`
  the caller read)
- `GET /healthz`, `GET /readyz` (drain gate + Postgres ping), `GET /metrics`

There is no route that writes the licence copy (it is fed by events; ADR 0010, decision 10) and none for the active session
of a unit. `no-active-session` and `invalid-licence-event` are the two slugs of the use cases no route answers: they stay in
`laterSlugs` in `catalogue_test.go`, a list that only shrinks.

A new route goes to `routes` in `server.go`, to the spec and to this list together; a new refusal goes to
`applicationEntries` in `errors.go` with its status and replay class, and to the spec text of every operation that can
answer it.

## Conventions

- Error shape: RFC 7807 `application/problem+json`, `type = https://errors.equipment-management.warehouse-systems.dev/<slug>`.
  The slug comes from `usecases.Problems()`; every catalogue entry declares its replay class (FINAL, RETRYABLE) in
  `errors.go`, and a unit test fails for one that does not. A transient database error is `503 temporarily-unavailable`
  with `Retry-After: 1`, never stored.
- Every `POST` and `PUT` requires `Idempotency-Key`; a replay is byte-identical and carries `Idempotency-Replayed: true`.
  A command that creates needs a fresh key per logical action, and so does every attempt of a command on a unit.
- Request bodies reject unknown fields (the schemas say `additionalProperties: false`), are at most 64 KiB and must be
  `application/json`. A command that takes no body refuses one. Lists answer `{items, nextCursor}`.
- Refusals that depend on state that moves (a unit's status, a pass, another session, a missing predecessor) are RETRYABLE;
  those that are a function of the request and of state that only moves one way (a published checklist version, a value out
  of range) are FINAL. The table of every slug is in ADR 0010, decision 8; `TestOnlyTheRefusalsALaterRequestCanChangeAreRetryable`
  pins it.
- A handler calls one use case. No handler calls a sibling context, publishes an event or writes outside the unit of work.
- Auth: none. The fleet-wide REST and MCP auth was reverted 2026-09-11 and the service is unauthenticated pending a fresh
  decision; `TestNoAuthMiddlewareReintroduced` in `internal/architecture/fitness_test.go` stays in sync if that changes.
