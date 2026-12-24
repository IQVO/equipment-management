# ADR 0009: The REST surface, replay classes and the API composition root

## Status

Accepted (2026-12-24).

## Context

[ADR 0007](./0007-application-layer-and-ports.md) defines the use cases and [ADR 0008](./0008-postgres-persistence.md)
the Postgres adapter that carries them. The equipment types and the availability of a unit now need their REST API
(`apis/openapi.yaml`), a binary that boots on Postgres, and the fleet rules for retried requests and problem documents.
This decision records how the inbound adapter, the idempotency store and `cmd/api` are built. It covers the types and
the units; the checklist templates, the inspections, the sessions, the site policy and the licence copy get their routes
in the next change, on the same framework. It adds no MCP tool, no Kafka message and no outbox.

## Decision

1. **Resources.** Plural kebab-case nouns, one handler per use case, commands as collection-style `POST`s:
   `POST|GET /equipment-types`, `GET|PUT /equipment-types/{code}`, `POST|GET /sites/{site}/equipment-units`,
   `GET /sites/{site}/equipment-units/{code}` and the commands of a unit, `POST .../out-of-service-periods`,
   `.../returns-to-service`, `.../defect-reports`, `.../charging-starts` and `.../charging-ends`, plus `/healthz`,
   `/readyz` and `/metrics`. A creation answers `201` with a `Location`; a replacement and every command on a unit
   answer `200` with the changed resource. A type is replaced as a whole by `PUT` with the `version` the caller read
   (ADR 0002, decision on versions): another version is `409 concurrent-update`.
2. **Bodies.** The view types of the application layer, `snake_case` JSON, instants RFC 3339 in UTC, the lift height of
   a type in metres with one decimal (the domain keeps decimetres; the conversion is exact both ways and a value that is
   not a multiple of 0.1 is `422 invalid-limits`). A value that is absent is left out of the answer, never written as
   `null` or zero. A list answers `{items, nextCursor}` and pages with `limit` (1 to 500, default 100) and `cursor`,
   because the guideline check (`.spectral/functions/restGuideline.js`) requires exactly those. A request body rejects
   unknown fields and trailing data. A body is at most 64 KiB (`413 payload-too-large`, by its declared length or by
   what is read, before the idempotency key is looked at) and must be `application/json` with no charset or UTF-8
   (`415 unsupported-media-type`); a request with no body takes no `Content-Type`. A command that takes no body
   (`returns-to-service`, `defect-reports`, `charging-starts`, `charging-ends`) refuses one with
   `400 malformed-request-body`, so nothing a caller sent is silently dropped. Every answer carries
   `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`. Not done, and accepted: a JSON object that repeats a
   member name is read with the last one winning (detecting it needs a decoder of our own); the 400 that `net/http`
   gives an invalid percent-escape in the path is its plain-text answer, written before the router.
3. **Problems.** Every non-2xx is `application/problem+json` with
   `type = https://errors.equipment-management.warehouse-systems.dev/<slug>`. The slug is the one the application layer
   names for a refusal (`usecases.Problems()`), stable per sentinel, and the same slugs serve MCP later. The adapter adds
   the ones of the edge: 400 `malformed-request-body`, `unknown-query-parameter`, `invalid-query-parameter`,
   `invalid-path-parameter`, `idempotency-key-required`, `idempotency-key-invalid`; 404 `not-found` for a path no
   operation has; 405 `method-not-allowed` with `Allow`; 409 `idempotency-key-reused`; 413; 415; 503
   `dependency-unavailable` (`/readyz`) and `temporarily-unavailable`. An unmapped error is `500 internal-error`; the
   cause is logged and never echoed. A refusal the application layer owns but no route of this change can raise (the
   template, inspection, session and policy ones) is listed in a test that can only shrink, so each later change removes
   its slugs from the list when it adds the route and must declare them in the spec.
4. **Transient database errors are mapped at the edge.** A SQLSTATE `40001` (serialization failure), `57014` (statement
   timeout), any of class `08` (connection exception), `57P01`, `57P02`, `57P03` (the server shutting down or not
   accepting connections) or `53300` (too many connections), or a network error anywhere in the error chain, is
   `503 temporarily-unavailable` with `Retry-After: 1`. The adapter reads the code through `SQLState()` and the network
   error through `net.Error`, without importing a driver; the repositories return the driver error unchanged. It is never
   stored under an idempotency key.
5. **Idempotency.** `Idempotency-Key` (1 to 128 printable ASCII) is required on every `POST` and every `PUT`
   (`idempotency-key-required`, `idempotency-key-invalid`). The fingerprint is method, escaped path, query and body. A
   replay is byte-identical and carries `Idempotency-Replayed: true`; the same key with another fingerprint is
   `409 idempotency-key-reused`. A creation needs a fresh key per logical action, and so does every attempt of a command
   on a unit: a key derived from the target state would replay a refusal that has since stopped being true. Every
   catalogue entry declares a replay class (`docs/idempotency-replay-classes.md`) and a unit test fails for an entry that
   does not. FINAL answers (successes and refusals that do not pass with time: `type-already-defined`, `invalid-*`,
   `unit-already-registered`, `type-has-units`, `unknown-out-of-service-reason`, `unknown-template`) are stored for 24
   hours and replayed. RETRYABLE ones are not stored and release the key: `not-found` and `type-not-found` (the
   type or the unit may be defined later), `concurrent-update`, `no-change`, `already-out-of-service`,
   `not-out-of-service` and `illegal-transition` (the status of a unit moves on). A `5xx` is never stored. The handler,
   the lookup and the store of a success run in one unit of work, so the aggregate, its events and the key commit
   together; a FINAL refusal is stored in a unit of its own after the handler's work rolled back; before an unstored
   refusal is answered the key is read again, so an in-flight duplicate replays the original's answer. The replay-class
   template of the fleet runs against this middleware on a real Postgres, copied verbatim.
6. **The idempotency store and the lock order.** `idempotency_keys` (migration `0004`) holds the key (a bytewise-collated
   text of 1 to 128 characters), the fingerprint, the status (200 to 499), the content type, the body and the instant it
   was stored. The store enforces the window on read and on write. A loop in `cmd/api` purges what is older than the
   window plus a five minute grace: one bounded delete per batch (500 rows, oldest first, rows another transaction holds
   are skipped), at most 100 batches per pass, every `IDEMPOTENCY_PURGE_INTERVAL` (default `1h`), counted on
   `equipment_management_idempotency_purged_rows_total`. The lock order of ADR 0004 (licence, then unit, then session)
   is enforced by `postgres.ErrLockOrder` inside the repositories. The idempotency row is not part of it: it is read and
   written by a store of its own, never by a repository, and it is a leaf. A success writes its key last in the
   transaction, after the handler took every lock it needs; a FINAL refusal writes it in a transaction of its own that
   holds nothing else. The only wait on the row is a second writer of the same key, which blocks on the primary key until
   the first transaction ends, and the holder of the key row waits for no lock of the order. The purge skips rows another
   transaction holds, so it never waits on a request. Neither the middleware nor the purge can therefore close a cycle
   with a command that locks licence, unit and session.
7. **Edge validation.** `site` is a canonical site code: 1 to 64 bytes of valid UTF-8, no control character, no
   surrounding whitespace, and the rule applies to the decoded value of every path parameter (the router hands a handler
   the raw segment when the request carries a raw path, so the adapter unescapes it first). A NUL in the path is `404`,
   in the query or a body `400`, before an idempotency key is recorded; a query that does not percent-decode is `400`; a
   limit, a cursor this service did not make, a class or a status that does not exist is `400 invalid-query`.
8. **Readiness.** `/readyz` is the drain gate plus a Postgres ping cached for three seconds; `/healthz` never flips.
9. **The unpublished sink is temporary.** The commands raise events through the `EventSink` port inside their unit of
   work. `cmd/api` wires a sink that accepts and drops them, named `unpublishedEvents`, because the outbox arrives with
   the events change: until then no domain event is published and nothing may consume one. That change replaces the sink
   and deletes it.
10. **`cmd/api`.** `runWith(ctx, getenv, onListen)` loads the configuration, applies the embedded migrations, opens the
    pool, builds the router and serves. `DATABASE_URL` is required: a missing one is a boot error naming it, raised
    before the listener binds, together with every other variable that is wrong. `MIGRATIONS_DATABASE_URL` defaults to
    `DATABASE_URL`, `HTTP_ADDR` to `:8080`, `SHUTDOWN_DRAIN_DELAY` to `5s` (a duration from 0 to five minutes),
    `LOG_LEVEL` to `info`, `IDEMPOTENCY_PURGE_INTERVAL` to `1h` (above 0, up to 24 hours), `OTEL_SERVICE_NAME` to
    `equipment-management`; `OTEL_EXPORTER_OTLP_ENDPOINT`, `SERVICE_VERSION` and `ENVIRONMENT` feed the telemetry. On
    SIGTERM `/readyz` flips to 503, the process waits the drain delay, drains HTTP, stops the purge loop (waiting for a
    pass in flight) and closes the pool last. The server bounds what it reads: 5 s for the headers, 30 s for the whole
    request, 120 s of idle keep-alive, 64 KiB of header. Postgres is the only runtime: no in-memory mode, and `cmd/`
    never imports the twin. The system clock reads the wall clock in UTC truncated to microseconds, the precision
    Postgres stores, so an instant read back equals the one written; ids are version 7 UUIDs.
11. **Observability.** Logs are JSON `slog` with `trace_id` and `span_id` of the active span; a request line holds the
    method, the route pattern, the status and the duration and never a body, a header or a query value. Server spans and
    the request-duration histogram come from the OpenTelemetry chi middleware (route pattern as the span name,
    `traceparent` propagated), exported over OTLP/gRPC without ever blocking the service; `/metrics` serves a private
    Prometheus registry.
12. **No call to a sibling context, no authentication.** A handler calls the use cases and nothing else: no request to
    another service runs inside a request, and the licence standing is read from the local copy (ADR 0006). There is no
    authentication layer anywhere in the fleet, and none is added here.

## Consequences

- A route without a spec operation, or the reverse, fails `TestRoutesAndSpecAgree`; every problem slug must appear in
  the spec; every status the router answered in a test must be declared for its operation; a catalogue entry without a
  replay class fails its test.
- `apis/openapi.yaml` is new in its pull request, so the spec-breaking gate has nothing to compare.
- Events are not published until the events change; a consumer cannot depend on them yet.
- Every side effect of a handler must live inside its unit of work: a direct publish, a counter incremented in the
  handler or a call to another service outside it would run once per concurrent duplicate, because the copies of a
  request that lose the idempotency race run their handler in a transaction of their own and are rolled back.
- A handler that panics with `http.ErrAbortHandler` aborts the connection; any other panic is a `500 internal-error`
  that does not echo it.
- A defect report on a unit that is not in use is `409 illegal-transition` (RETRYABLE), the refusal the application layer
  raises; there is no separate slug for it.

## Related

- [ADR 0002](./0002-equipment-model-and-status-machine.md),
  [ADR 0004](./0004-equipment-sessions-refusals-lock-order-and-timers.md),
  [ADR 0006](./0006-local-copies-consumed-contracts-and-event-catalogue.md),
  [ADR 0007](./0007-application-layer-and-ports.md), [ADR 0008](./0008-postgres-persistence.md).
