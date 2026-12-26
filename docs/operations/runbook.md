# Runbook: equipment-management

One pod runs the REST API and, in the same process, the outbox relay, the purge loop and the session sweep. Postgres and Kafka are
the only runtime. The alert rules are in [alerts.md](alerts.md). A second pod, the read-only MCP server, exists only when the
chart value `mcp.enabled` is true (it is false by default): see "The read-only MCP server" below.

## Before the first sync: the topic

The one topic this service writes is `warehouse.equipment-management.events`. The service and the chart never create it, and the
integration broker has auto-creation off on purpose: a group consumer that starts before its topic exists is never assigned its
partitions. Create it with the infrastructure, before the first sync, with a fixed partition count (units are keyed by unit id, so
the count is never changed without the fleet's partition scale-up procedure):

```
kafka-topics.sh --bootstrap-server <brokers> --create --if-not-exists \
  --topic warehouse.equipment-management.events --partitions 8 --replication-factor 1
```

The database and its role are created by the infrastructure's one Job per role, not by an initdb script. The pod runs the
embedded migrations at boot, over `MIGRATIONS_DATABASE_URL` when the Secret has that key (a direct connection) and over
`DATABASE_URL` otherwise.

## Alert: `equipment_management_outbox_oldest_unpublished_age_seconds` high

Events are waiting in `outbox_events`. The API keeps serving; commands commit and their events queue.

1. Look at the relay log lines `outbox relay pass failed` (they carry the error and the retry delay). A Kafka error means the
   brokers or the topic: check that the topic exists and the brokers answer. The relay recovers by itself once the send works.
2. A gauge that stays high while the relay log is quiet and `equipment_management_outbox_relay_passes_total` does not move means
   the relay loop is not running: restart the pod.
3. Count the backlog: `SELECT count(*), min(created_at) FROM outbox_events WHERE published_at IS NULL;`

Nothing is lost while the backlog grows: it is delivered in order per unit once the cause is fixed. Consumers must guard by the
`version` of the unit (ADR 0011).

## Alert: `equipment_management_outbox_parked` above zero

A row failed `OUTBOX_MAX_ATTEMPTS` times (20 by default) or the broker refused it for good (a message too large, an invalid
message). It is no longer claimed, was logged once at ERROR with its id, topic, type and key, and keeps its last error. Rows of
the same unit queued behind it are NOT held back (a parked row does not block later rows of its key), so the consumers have
already seen newer events of that unit: check the type of the parked row first, an `EquipmentSignedOff` is the urgent one.

```
SELECT id, event_type, key, attempts, last_error, created_at
FROM outbox_events WHERE published_at IS NULL AND attempts >= 20 ORDER BY id;
```

Fix the cause (the topic, the broker limits), then re-arm the row so the relay picks it up again:

```
UPDATE outbox_events SET attempts = 0 WHERE id = 12345;
```

A re-armed row can arrive after newer events of the same unit; consumers apply an event only when its `version` is higher than
what they hold, so that is harmless.

## Alert: `equipment_management_outbox_failed_total` rate above zero

Sends to Kafka are failing. The same checks as the age alert. A short burst during a broker restart is expected and clears by
itself; a failure that lasts five minutes is not.

## Shutdown

`terminationGracePeriodSeconds` must exceed `SHUTDOWN_DRAIN_DELAY` + 50 s (HTTP drain 10 s, relay send 15 s, purge pass 10 s,
sweep pass 10 s, telemetry flush 5 s); the chart refuses a smaller value. Raise both together. A pod killed mid-send can publish a row
without marking it: the next start sends it again with the same event id, and consumers deduplicate by id.

## The read-only MCP server (second pod, off by default)

`cmd/mcp` (ADR 0014) is a separate binary in the same image (`/app/mcp`), run by its own Deployment `<release>-mcp` and Service
on port 8090 when `mcp.enabled` is true. It reads Postgres through a pool whose every transaction is `READ ONLY` and never
touches Kafka, so a broker outage does not affect it and the outbox alerts above say nothing about it. It offers six read tools,
one resource and one prompt; nothing in it signs anyone on or off. There is no auth: the access boundary is the cluster and the
Agent Router.

Turn it on (warehouse-infra values, not this repository): `mcp.enabled: true`, and for the route `mcp.route.enabled: true` with
`gatewayApi.enabled: true`; the route's `parentRefs` come from the platform file (the Agent Router, never the Kong gateway) and
its path is `/api/mcp/equipment-management`, rewritten to `/mcp`. Check the node has a pod slot first: it is one more pod.

Check it: `GET /healthz` answers 200 while the process is up (it is also the readiness probe: the pool dials Postgres lazily, and
a tool answers an `internal-error` while the database is down). Through the Agent Router, a client lists the tools at
`/api/mcp/equipment-management` and calls `get_equipment_unit` with a site and a unit code.

When something is wrong:

- **Boot fails with a JSON line naming a variable**: `DATABASE_URL` is required and `LOG_LEVEL` must be debug, info, warn or
  error. The line names every bad variable at once.
- **Boot fails with `migrations`**: the boot migrations run on `MIGRATIONS_DATABASE_URL` (the direct connection), not on the pooled
  `DATABASE_URL`; the same Secret key as the api's.
- **A tool answers `internal-error`**: the use case failed for a reason that is not the request's. The pod log has one ERROR line
  with the SQLSTATE, never the row values. Any other answer is a REST problem slug (`not-found`, `invalid-unit`, `invalid-query`,
  `invalid-template`, `invalid-type`) with the REST meaning.
- **A tool refuses a status**: the unit status filter is a closed list (AVAILABLE, IN_USE, AWAITING_INSPECTION, OUT_OF_SERVICE,
  CHARGING). The schema says so in the refusal.
- **Calls cut after 15 seconds through the router**: the route needs `timeouts.request: "0s"` (the chart default); an edited value
  brings Envoy's default back.
- **SQLSTATE 25006 in a log**: something tried to write through the read-only pool. The binary has no write seam, so this is a
  defect to report, not an operating condition; the tests fail first.

The pod's CPU and memory requests (25m, 32Mi) are the sibling servers' and have not been measured for this service.
