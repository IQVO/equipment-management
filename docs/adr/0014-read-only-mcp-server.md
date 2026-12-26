# ADR 0014: A read-only MCP server, as a second pod

Status: accepted (2026-12-26)

## Context

An agent that supervises a warehouse asks what the REST API answers to a person: which units a site has, whether one is fit to
use, who is signed on to what, how the site is configured. The fleet gives every bounded context one MCP server for that, as an
additive inbound adapter over the use cases the REST adapter already calls (Streamable HTTP, the official Go SDK, a separate
`cmd/mcp` binary, no auth: `.claude/rules/fleet/no-auth-and-mcp.md`). This context has none yet. ADR 0001 left it for last and
ADR 0013 records that the service has no MCP server and no A2A agent.

Two limits shape it. The cluster has little room, so a second pod is a cost the owner decides on. And the actions a person takes
here (signing on and off, an inspection, a defect report) are floor actions with a person present, which an agent must not be
able to take.

## Decision

1. **A separate binary and a second pod, off by default.** `cmd/mcp` is its own composition root, built into the same image
   (`/app/mcp`; the Dockerfile builds every `cmd/*`), run by a second Deployment with its own Service. The chart value
   `mcp.enabled` is false: nothing is rendered until the platform turns it on. The MCP server does not share the api pod: the
   fleet has no such mode (the only co-location, `agents.colocate`, merges an MCP and an A2A container and needs both), and
   adding one is a fleet decision this ADR does not take. The Postgres adapter, the use cases and the domain are unchanged
   in behaviour.
2. **Read-only, every tool L1.** Six tools, each a thin call into a query the REST API already answers (`GET`):

   | tool | use case | REST |
   |---|---|---|
   | `list_equipment_units` | `ListUnits` | units of a site, by status or type |
   | `get_equipment_unit` | `GetUnit` | one unit: status, type, out-of-service reason, last pass, inspection due |
   | `list_active_equipment_sessions` | `ListSessions` with status ACTIVE | sessions of a site |
   | `get_equipment_session` | `GetSession` | one session |
   | `get_site_equipment_policy` | `GetSitePolicy` | the effective policy (the default when none is stored) |
   | `get_checklist_template` | `GetTemplate` | one published version of a checklist |

   Not offered, on purpose: sign-on, sign-off, an inspection, a defect report, taking a unit out of service or back, a policy
   change, defining a type or publishing a checklist, the licence feed. They are writes, and a person is present for the first
   four. Reading the inspections of a unit, the types and a unit's active session by unit are also left out: the six answer the
   questions above. A seventh read is a query added to `usecases.Reader`, its tool and a line of the registry golden; the first
   write is a new ADR that grants it.
3. **Authority: L1 for all six.** Each returns facts held by this context and changes nothing. `inspection_valid_until` is a
   derived fact (the last pass plus the site's validity window), not a proposed action. A tool that ranks units or proposes a
   next step would be L2 and needs its own decision. The level is declared in `com.warehouse/authority` and pinned in
   `tool_registry.golden.json`.
4. **The seam is `usecases.Reader`, not the Service.** `usecases.NewReader(ReadDeps)` takes the four repositories the six reads
   touch (units, policies, sessions, templates) and exposes six methods, each delegating to the Service query of the same name.
   There is no unit of work, clock, id generator, event sink, licence port or write method to reach, so no domain logic is added
   and the type cannot grow a write by accident: a test pins the method set and the port set.
5. **Read-only is enforced in code, not by a connection option.** A transaction pooler can refuse the
   `default_transaction_read_only` startup parameter, so `postgres.NewReadOnlyPool` returns a pool whose every transaction is
   begun `READ ONLY` (`begin`), and a repository read outside a unit of work runs in a read-only transaction of its own instead
   of an autocommit statement. A write through any path (a repository, a unit of work, a raw statement) fails with SQLSTATE
   25006 and changes nothing; the integration test fingerprints every public table before and after. The unit of work, the
   outbox writer and the relay now begin their transactions through the same `begin`, which states READ COMMITTED explicitly
   (the default) and adds no statement: `cmd/api` behaves as before. The boot migrations run on `MIGRATIONS_DATABASE_URL`, the
   direct DSN, and the pool on `DATABASE_URL`; tests pin which step uses which (a bogus migrations URL is the error and names
   itself; the pool's `application_name` shows in `pg_stat_activity`). The database role is the api's: the pool refuses writes,
   the role would not. A role limited to SELECT would be a second wall; it needs the infrastructure and is not done here.
6. **Sensors.** The fleet's read-only sensor pair is copied verbatim into `internal/architecture/` with this repo's config
   (`agent_readonly_config_test.go`): the surface may reference only `usecases.NewReader`, `ReadDeps`, the two query types and
   `Describe`, and only the read constructors of the Postgres adapter; no Kafka, no events encoder, no outbox, no memory double,
   no REST adapter, no housekeeping loop, no write verb on any value, no raw driver. `TestMCPAdapterDependencyRule` (nothing but
   `cmd/mcp` imports the adapter, and it imports no other adapter), `TestEveryMCPToolDeclaresAuthority`,
   `TestMCPOptionalToolInputsCarryOmitempty` and `TestNoAuthMiddlewareReintroduced` now have an adapter to check. The registry
   golden pins every tool, schema, annotation and level.
7. **Shapes.** Inputs and outputs use the REST bodies' snake_case names. Identifiers are opaque (site, unit code, session id,
   template id); the unit status of the list filter is a closed enum published in the schema from the domain's five statuses, and
   an unknown value is refused by the schema and again by the use case, never defaulted. Optional inputs carry `omitempty`. A list
   takes `limit` (1 to 500) and an opaque `cursor` and answers `next_cursor`. No output carries a name, contact data, a photo or an
   operator's free text: an associate and a station are opaque ids, a reason is a code. The only text an author wrote is the
   wording of a checklist item. A refusal is a tool error `<slug>: <detail>` whose slug is the REST problem slug, taken from the
   same table (`usecases.Describe`); an error outside it is `internal-error` and the log line carries its SQLSTATE, never the
   values the database quoted. A site is not a registered thing in this context, so a site with no units or no active session
   answers an empty list, as the REST API does, not a not-found.
8. **One resource, one prompt.** The resource template `warehouse://equipment-management/sites/{site}/policy` loads one site's
   policy; it is scoped, not a dump. The prompt `explain_sign_on_refusal` (a site and a unit code) is the procedure for a unit
   nobody can sign on to: what to read, in which order the refusals of ADR 0004 are tried, when to escalate. Its arguments refuse
   control characters and are substituted in one pass.
9. **Transport and edge.** Streamable HTTP only, stateless (no `Mcp-Session-Id`, no handshake needed), on `:8090`, `/mcp` and `/`.
   One `mcp.tool <name>` span per call with `gen_ai.operation.name`, the tool name and the authority; a failure records the slug
   only. No auth of any kind (fleet decision). The route is the Agent Router's, `/api/mcp/equipment-management` rewritten to `/mcp`,
   with no Kong annotation and no fallback to the Kong parentRefs (warehouse-infra ADR 0014 and 0015); it renders only with
   `gatewayApi.enabled`, `mcp.enabled` and `mcp.route.enabled`.
10. **No A2A agent for this context.** No use case here delegates work, and the fleet's a2a rule allows delegation only. A
    read-only charter would give a read-only agent; nobody needs one. If one is built, it gets its own ADR and a sixth line in the
    sensor config.

## Consequences

- One more pod when switched on: 25m CPU and 32Mi requested by default, copied from the sibling servers and **not measured** for
  this service. The cluster's room for it is the owner's call; the chart ships it off.
- Anyone who can reach the Service or the route can read which associate (by opaque id) is signed on to which unit, at which
  station, and since when. That is what the REST API shows too, and the fleet runs unauthenticated; but an associate id is the
  closest thing to personal data this context holds, and an edge policy that exposes fewer tools than the cluster does (the Agent
  Router's tool selector) is the place to withhold the two session tools if that is wanted. The tools are `confirmation: none`
  reads, so the generated capability graph lists them as such.
- The MCP pod runs the boot migrations too, so it may start before the api; both take golang-migrate's lock and the second finds
  nothing to do. This is the one schema-writing step in the binary, and it runs on the direct DSN, not through the pool.
- The tools read the same rows as the REST API; a read can return a unit between two commands of one use case's unit of work only
  as each query allows (READ COMMITTED), as REST reads do.
- `list_active_equipment_sessions` and `list_equipment_units` page; a caller that needs every row follows `next_cursor`.
- Read-only is a property of the code and the pool, checked by tests, not of the database role (decision 5).

## Not done, and why

- Not run on a cluster and not behind the Agent Router: nothing is deployed and no infrastructure change is made. The warehouse-infra
  values (`mcp.enabled`, `mcp.route`), the generated agent catalogue and the system assets of a release are the owner's steps.
- No conformance probe against a live server. The wire behaviour is tested with the SDK's in-memory transport and over real
  Streamable HTTP in the unit tests, and against a real Postgres in the integration tests.
