# ADR 0013: Fleet observability standard v2

Status: accepted (2026-12-25)

## Context

The service exported server spans and runtime metrics, but its database calls and published messages were invisible,
and probes filled traces and metrics. The fleet standard v2 (base: order-management) closes these gaps.

## Decision

- Every pgxpool is traced by otelpgx through `outbound/postgres/pgtrace`, which removes error text (SQLSTATE stays),
  and records pool statistics.
- The relay's Kafka sink opens one producer span per message, a child of the trace stored in the outbox row. A row
  stored without a trace is published with its headers unchanged. A failed send is logged with that span's ids.
- `/healthz` and `/readyz` have no spans, request metrics (OTLP or Prometheus) or request log lines.
- The request log line carries a `request_id`; a caller's `X-Request-Id` is kept only when it is a short plain token.
- Logged errors replace a Postgres message, which quotes row values, with its SQLSTATE (`application/errdesc`).
- OTLP counters `equipment_management.session.signed_on` and `equipment_management.inspection.recorded`, labelled
  `outcome` and `reason` (a problem slug), sit behind the port `ports.BusinessMetrics`.

This service has no Kafka consumer, outbound HTTP client or A2A agent; the standard's rules for those do not apply
yet. (When this ADR was written it had no MCP server either; ADR 0014 adds one, whose span per tool call and trace-aware
logger are in `cmd/mcp` and the adapter.)

## Consequences

The counters are recorded when the use case returns. Under the Idempotency-Key middleware the unit of work commits
after that, so a command whose commit then fails is counted although nothing was stored.
