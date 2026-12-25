# Alerts: equipment-management

The chart ships no alert objects. In this fleet the alert rules live in the infrastructure repository (its alerting rules file),
next to the rules of the other contexts, so the rule text is kept here for registration there. Nothing below is applied by this
repository.

## Why the outbox is the thing to watch

Every fact this service publishes leaves through the transactional outbox and the in-process relay. The worst case is an
**unpublished `EquipmentSignedOff`** (or the availability change that follows it): a consumer that has not heard the sign-off
keeps granting a station the capabilities of a unit nobody is operating any more. The same holds for a unit taken out of
service: the consumer keeps the unit available. A broker outage does not take the API out of service (`/readyz` looks at
Postgres only), so nothing else will tell an operator that events stopped leaving. The three signals are:

| Metric | Meaning |
|---|---|
| `equipment_management_outbox_oldest_unpublished_age_seconds` | age of the oldest row not yet published, 0 when drained |
| `equipment_management_outbox_parked` | unpublished rows at the attempt cap: no longer claimed until an operator re-arms them |
| `equipment_management_outbox_failed_total` | counter of failed sends to Kafka |

Two supporting signals: `equipment_management_outbox_relay_passes_total` moves while the relay loop is alive, and the three
backlog gauges disappear from `/metrics` when the backlog read fails (the series going missing is the signal).

## Rules

Prometheus rule syntax. The `for` times keep a broker restart (seconds) from paging; the relay retries with backoff up to 30 s,
so a minute of age is already several failed passes. Add the label selector of the target scrape (`job` or `service_name`) when
registering.

```yaml
groups:
  - name: equipment-management-outbox
    rules:
      - alert: EquipmentOutboxOldestUnpublishedAgeHigh
        expr: max(equipment_management_outbox_oldest_unpublished_age_seconds) > 60
        for: 2m
        labels: {context: equipment-management, severity: warning}
        annotations:
          summary: "equipment-management: events are not leaving the outbox"
          description: "The oldest unpublished outbox row is {{ $value | humanizeDuration }} old. Kafka is unreachable or a head row keeps failing. A pending sign-off leaves a station with the capabilities of a unit that is gone."
          runbook_url: "https://github.com/IQVO/equipment-management/blob/develop/docs/operations/runbook.md"
      - alert: EquipmentOutboxOldestUnpublishedAgeCritical
        expr: max(equipment_management_outbox_oldest_unpublished_age_seconds) > 300
        for: 5m
        labels: {context: equipment-management, severity: critical}
        annotations:
          summary: "equipment-management: the outbox has not drained for five minutes"
          description: "The oldest unpublished outbox row is {{ $value | humanizeDuration }} old: sign-offs and out-of-service changes are not reaching their consumers."
          runbook_url: "https://github.com/IQVO/equipment-management/blob/develop/docs/operations/runbook.md"
      - alert: EquipmentOutboxParked
        expr: max(equipment_management_outbox_parked) > 0
        for: 1m
        labels: {context: equipment-management, severity: critical}
        annotations:
          summary: "equipment-management: an outbox row is parked and will not be sent"
          description: "{{ $value }} outbox row(s) reached OUTBOX_MAX_ATTEMPTS or were refused by the broker for good. They stay unpublished until an operator re-arms them. If one is a sign-off, a station keeps the capabilities of a dead unit."
          runbook_url: "https://github.com/IQVO/equipment-management/blob/develop/docs/operations/runbook.md"
      - alert: EquipmentOutboxSendsFailing
        expr: sum(rate(equipment_management_outbox_failed_total[5m])) > 0
        for: 5m
        labels: {context: equipment-management, severity: warning}
        annotations:
          summary: "equipment-management: sends to Kafka keep failing"
          description: "The relay failed {{ $value | humanize }} sends per second over the last five minutes. Check the brokers and the topic."
          runbook_url: "https://github.com/IQVO/equipment-management/blob/develop/docs/operations/runbook.md"
      - alert: EquipmentOutboxMetricsMissing
        expr: absent(equipment_management_outbox_oldest_unpublished_age_seconds)
        for: 10m
        labels: {context: equipment-management, severity: warning}
        annotations:
          summary: "equipment-management: the outbox gauges are missing"
          description: "The service is down, not scraped, or its backlog read fails (the gauges are left out then). Nothing is watching the outbox."
          runbook_url: "https://github.com/IQVO/equipment-management/blob/develop/docs/operations/runbook.md"
```

The last rule is the only one that fires with no data; it also fires for a service that is not deployed, so register it
together with the deploy, not before.
