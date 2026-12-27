# CLAUDE.md — equipment-management

`equipment-management` is a bounded context of the `warehouse-systems` fleet (GitHub org `IQVO`, Go module
github.com/claudioed/equipment-management, scaffolded from warehouse-harness-template). It is a Supporting
subdomain at the WMS tier and answers one question: which operator-handled equipment (powered trucks, mobile
aids, devices) exists, is each unit fit to use, and who is using it. It does NOT own the capability vocabulary
(process-path-management), who holds a licence (workforce-scheduling), whether a station may lease a task
(fulfillment-execution), robots (amr-fleet-control) or the automated equipment of the warehouse control layer.
Richest aggregate: `Unit` (package `equipment`). Binaries: the API (cmd/api) and, off by default, a read-only MCP server (cmd/mcp, ADR 0014; chart
`mcp.enabled`).

## Hard rules (each one cost an incident or is fitness-tested)

1. **Hexagonal dependency rule.** The domain layer (internal/domain) depends on nothing internal but domain;
   the application layer only on domain and application; inbound and outbound adapters never depend on each
   other; only cmd/ wires layers. No JSON tags, SQL or HTTP types in the domain. `make arch-test` enforces it
   (`internal/architecture/architecture_test.go`).
2. **Real infrastructure at runtime.** A cmd/ binary never imports the in-memory adapters (test doubles only;
   the fleet runs on real Postgres and Kafka): `TestRuntimeBinaryHasNoInMemoryAdapters`. No `.go` file at the
   module root (`TestNoGoFilesAtRepoRoot`); the godog runner lives in features/.
3. **No auth layer on REST or MCP** (fleet-wide revert 2026-09-11): never add bearer/JWT/API-key middleware
   (`TestNoAuthMiddlewareReintroduced`). Agent authority is declared per MCP tool / A2A skill instead
   (`.claude/rules/fleet/agent-authority.md`).
4. **No outbound calls to sibling contexts without an ADR.** Cross-context data arrives as events kept in
   local copies (`.claude/rules/fleet/context-boundaries.md`).
5. **An ADR comes first** for a new cross-context contract or any auth. Repo-specific rules (ADR 0001 to 0014):
   associates are opaque ids, no names, contact data, free text or photos, reasons are codes; every type
   grants `equip:<type code>` and no other type's `equip:` capability; `out_of_service` exists exactly while a
   unit is OUT_OF_SERVICE; every unit event carries the unit's version and its status AFTER the command.
   A published checklist version never changes and an inspection holds answer codes only; freshness is hours
   from the last pass (1..24, default 8), judged at sign-on only. A session is ACTIVE exactly while its unit is
   IN_USE (at most one ACTIVE session per unit and per associate); a unit in use leaves service only through
   `session.TakeOutOfService` / `session.ReportDefect`, which end the session first; the sign-on refusals have a
   fixed order (ADR 0004); `licence_check` and `pre_use_gate` are per-site and off by default, and
   `licence_check` cannot be turned on before the licence feed is live (ADR 0005). The application layer runs one
   unit of work per command and takes locks in the order licence copy, unit, session; anything that ends a unit's
   use (a sign-off, the cap, a licence that no longer holds, taking the unit out of service or a defect) ends the
   session in the same unit of work; every refusal has a stable slug and a replay class (`usecases.Describe`);
   foreign data is an event-fed local copy and no sibling is ever called (ADR 0006, 0007). The Postgres
   adapter takes row locks in that order and refuses any other (`postgres.ErrLockOrder`); a sign-on holds
   the licence row for share; checklist versions and inspections are append-only in the database and a
   shipped migration is never edited (ADR 0008). Every POST and PUT needs an `Idempotency-Key` and every
   problem slug declares its replay class in `apis/openapi.yaml` (ADR 0009). Every event of one command carries
   the unit's version after the command; consumers keep the highest `version` per `unit_id` (ADR 0011).
   Capabilities are `access:<CLASS>` with one upper-case class from the vocabulary owner, and `hu:` or `equip:` in
   lower case; the event spec carries no capability pattern, the producer enforces the grammar (ADR 0012).
   **The MCP server is read-only (ADR 0014).** It reaches the database only through `postgres.NewReadOnlyPool` and
   the use cases only through `usecases.Reader`; a write tool needs a new ADR and authority L3 or above
   (`TestAgentSurfacesAreReadOnly`, `TestMCPAdapterDependencyRule`).
6. **Events: CloudEvents 1.0 is MANDATORY** on every Kafka message produced or consumed (structured mode,
   no flat envelope, no dual-write, no dual-read, no envelope toggle; `TestNoEventEnvelopeToggleOrFlatEnvelope`).
   Build and decode ONLY through the generated CloudEvents helper package (from
   `templates/cloudevents/cloudevents.go.tmpl`, in `internal/adapters/kafka/cloudevents`); `type` is
   `com.warehouse.wms.equipment-management.<entity>.<EventName>`, with `source` and
   `dataschema` exactly as that helper builds them. A breaking payload change is a new `.v2` type, never a
   mutation. Consumers dispatch on the FULL `type`, dedupe on `id`, and skip/DLQ (never crash on) anything
   that fails validation. Full rule: `.claude/rules/integration-events.md`.
7. **Events leave through the transactional outbox only**: the aggregate save and the encoded CloudEvents
   commit in one transaction; a relay publishes. Never write to Kafka from a handler or a use case.

<!-- harness:system-assets:start (generated by tools/migrate_v4.py in warehouse-harness-template; do not hand-edit) -->
## System assets: every contract change produces a new asset

A change to a REST API, an event (channel, type, payload), an MCP tool, an A2A skill, or a call this context makes or an event it consumes is only done when the release that carries it has its folder `system/<version>/` on develop. Order: merge the change, release, deploy, then build the folder with the `system-assets-release` skill and PR it. Update `system/interactions.overlay.yaml` in the SAME PR as the integration change. The fleet `harness-health` report flags a release without its folder.
<!-- harness:system-assets:end -->

## Commands

```bash
make check-fast   # fmt-check + vet + arch-test: run before saying "done"
make check        # fmt-check vet build lint test
make check-all    # check + coverage + arch-test + bdd (the full local gate)
make integration  # real Postgres/Kafka via testcontainers (needs Docker)
make mutation     # gremlins on the richest aggregate (thresholds in .gremlins.yaml, measured first)
make guide-lint   # these guides: skills load, references resolve, context budget
make harness-test # unit-test the agent hooks
bash charts/equipment-management/tests/render_test.sh   # chart render assertions (needs helm); also python3 charts/equipment-management/tests/test_service_selectors.py and test_kong_config.py (need PyYAML)
make contract     # Schemathesis over apis/openapi.yaml (needs DATABASE_URL and st)
make api-lint     # spectral over apis/openapi.yaml and apis/asyncapi.yaml
```

`cmd/mcp` listens on `:8090`; the MCP route belongs to the Agent Router, never Kong.

The API serves the REST surface for equipment types and units, checklist templates, inspections, sessions and site policy (`apis/openapi.yaml`, `docs/adr/0009-rest-surface.md`, `docs/adr/0010-rest-surface-checklists-inspections-sessions-policy.md`) over Postgres and runs the session sweep every `SESSION_SWEEP_INTERVAL`: `DATABASE_URL` is required (no in-memory mode), the variables are listed in `cmd/api/main.go`. It publishes the six events of `apis/asyncapi.yaml` through the outbox relay (`KAFKA_BROKERS` is required; `docs/adr/0011-cloudevents-events-and-outbox.md`).

The chart `charts/equipment-management/` renders one Deployment; every variable `cmd/api` reads must be rendered by it (`tests/render_test.sh` derives the list from the Go sources), and `terminationGracePeriodSeconds` must exceed the sum of the shutdown bounds (`charts/equipment-management/templates/_helpers.tpl`). Alert rules and the runbook are in `docs/operations/`.

## Where things are written down (read before editing the matching area)

- `.claude/rules/domain-model.md`: ubiquitous language, aggregates, events, use cases.
  `.claude/rules/rest-api.md`: endpoints and error slugs.
  `.claude/rules/integration-events.md`: published/consumed events and the CloudEvents rule.
- `.claude/rules/fleet/`: fleet-wide rules copied from the harness template; never edit them here
  (their canonical copies live in warehouse-docs, agents/fleet).
- `HARNESS.md`: what each sensor runs and why. `INCIDENTS.md`: the fleet incident log (template-managed,
  byte-identical in every repo; add a row in warehouse-harness-template first).
  `.claude/memory/MEMORY.md`: this repo's own durable heuristics.
- `docs/operations/alerts.md` and `docs/operations/runbook.md`: the outbox alert rules, the topic prerequisite and the parked-row re-arm steps.
- `docs/before-first-release.md`: packaging checklist to finish before the first develop -> main release.
  ADRs go in docs/adr once the first decision is written.

harness-template: v4

<!-- harness:scoped-rules:start (generated by tools/migrate_v3.py in warehouse-harness-template; do not hand-edit) -->
## Scoped rules and harness

Claude Code loads each rule below automatically when you touch the matching paths. OpenCode and Codex do NOT: read the rule BEFORE editing matching files.

| When touching | Read |
|---|---|
| `internal/adapters/**/kafka/**`, `internal/adapters/outbound/events/**`, `apis/asyncapi*` | `.claude/rules/integration-events.md` |
| `internal/adapters/inbound/http/**`, `apis/openapi*.yaml`, `apis/openapi/**` | `.claude/rules/rest-api.md` |

Hooks (`scripts/harness/hook.py`, wired for Claude Code, Codex and OpenCode) block pushes to develop/main, `--no-verify`, bare `rm -rf`, and edits to generated files, and feed gofmt/vet findings back after each edit. Before saying "done" run `make check-fast`; the full gate is `make check-all`. Write the failing test first and watch it fail; changing an existing assertion, or lowering a gate threshold, needs a `changed because: <reason>` comment in the same file (the Stop gate runs `scripts/harness/diff_guard.py`). `HARNESS_OFF=1` disables the hooks when debugging the harness itself.
<!-- harness:scoped-rules:end -->
