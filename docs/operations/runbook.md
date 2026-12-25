# Runbook: equipment-management

One pod runs the REST API and, in the same process, the outbox relay, the purge loop and the session sweep. Postgres and Kafka are
the only runtime. The alert rules are in [alerts.md](alerts.md).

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
