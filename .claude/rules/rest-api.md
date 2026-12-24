---
paths:
  - "internal/adapters/inbound/http/**"
  - "apis/openapi*.yaml"
  - "apis/openapi/**"
---

# REST API (inbound adapter)

Every route and the use case it runs, kept in sync with `apis/openapi.yaml` (`TestRoutesAndSpecAgree` fails when they
disagree; the `docs-api-drift` CI job fails if generated docs disagree with the spec). This file is documentation for an
agent, not generated: keep it accurate. The decisions are in `docs/adr/0009-rest-surface.md`.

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
- `GET /healthz`, `GET /readyz` (drain gate + Postgres ping), `GET /metrics`

The routes of the checklist templates, the inspections, the sessions, the site policy and the licence copy come with the
next change: add them to `routes` in `server.go`, to the spec and to this list together.

## Conventions

- Error shape: RFC 7807 `application/problem+json`, `type = https://errors.equipment-management.warehouse-systems.dev/<slug>`.
  The slug comes from `usecases.Problems()`; every catalogue entry declares its replay class (FINAL, RETRYABLE) in
  `errors.go`, and a unit test fails for one that does not. A transient database error is `503 temporarily-unavailable`
  with `Retry-After: 1`, never stored.
- Every `POST` and `PUT` requires `Idempotency-Key`; a replay is byte-identical and carries `Idempotency-Replayed: true`.
  A command that creates needs a fresh key per logical action, and so does every attempt of a command on a unit.
- Request bodies reject unknown fields (the schemas say `additionalProperties: false`), are at most 64 KiB and must be
  `application/json`. A command that takes no body refuses one. Lists answer `{items, nextCursor}`.
- A handler calls one use case. No handler calls a sibling context, publishes an event or writes outside the unit of work.
- Auth: none. The fleet-wide REST and MCP auth was reverted 2026-09-11 and the service is unauthenticated pending a fresh
  decision; `TestNoAuthMiddlewareReintroduced` in `internal/architecture/fitness_test.go` stays in sync if that changes.
