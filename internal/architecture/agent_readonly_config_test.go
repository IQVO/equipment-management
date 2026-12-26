// The repo's half of the read-only agent sensor (agent_readonly_fitness_test.go and
// agent_readonly_methods_fitness_test.go are verbatim copies of the harness template's). Adopted for the MCP surface:
// its charter is READ-ONLY (docs/adr/0014-read-only-mcp-server.md, every tool L1). Allowlist a READ identifier only (a
// reader constructor, a view type, the read-only pool); never a write use case, the unit of work, the outbox, a lock or
// the idempotency store.
//
// The package's modulePath constant (architecture_test.go) is the module path both halves build import paths from; it
// must be the module line of go.mod.
package architecture

// agentSurfaces is every read-only agent surface of the service. This context has an MCP server and no A2A agent
// (ADR 0014): a listed surface whose adapter or cmd/ directory is missing fails the sensor, so an A2A agent is added
// here, with its own ADR, when it is built.
var agentSurfaces = []agentSurface{
	{name: "mcp", adapterDir: "../adapters/inbound/mcp", cmdDir: "../../cmd/mcp", reads: agentReads, forbidSibling: "/internal/adapters/inbound/a2a"},
}

// agentReads is the exact method set of the adapter's `Reads` interface (the seam the adapter is built over): the six
// queries of usecases.Reader.
var agentReads = []string{"GetSession", "GetSitePolicy", "GetTemplate", "GetUnit", "ListSessions", "ListUnits"}

// agentGuardedPackages maps the import-path SUFFIX of each guarded package to its allowlist key. A guarded package is
// referenced only through its own name (no alias, no dot import) and only for the identifiers agentAllowedSelectors lists.
var agentGuardedPackages = map[string]string{
	"/internal/application/usecases":       "usecases",
	"/internal/application/ports":          "ports",
	"/internal/adapters/outbound/postgres": "postgres",
}

// agentAllowedSelectors maps an allowlist key to the identifiers agent sources may reference through it. Anything else
// is a violation: a new write use case is refused without being named first.
var agentAllowedSelectors = map[string][]string{
	"usecases": {"NewReader", "ReadDeps", "ListUnitsQuery", "ListSessionsQuery", "Describe"},
	"ports":    {},
	"postgres": {"MigrationsURL", "RunMigrations", "NewReadOnlyPool", "NewUnitRepo", "NewPolicyRepo", "NewSessionRepo", "NewTemplateRepo"},
}

// agentForbiddenImports are import-path fragments no agent source may use, and why. A fragment starting with "/" is
// relative to modulePath.
var agentForbiddenImports = map[string]string{
	"a2a-go/v2/a2aclient":                "an outbound A2A client (the agent only answers)",
	"github.com/segmentio/kafka-go":      "Kafka: a read-only surface never dials Kafka",
	"/internal/adapters/outbound/kafka":  "Kafka: a read-only surface publishes no fact",
	"/internal/adapters/kafka":           "the CloudEvents helper and the fact consumers: only cmd/api produces and consumes",
	"/internal/adapters/inbound/kafka":   "the fact consumers: only cmd/api consumes",
	"/internal/adapters/outbound/events": "the event encoder of the outbox: a read-only surface publishes no event",
	"/internal/adapters/outbound/outbox": "the outbox relay: a read-only surface never publishes",
	"/internal/adapters/outbound/memory": "the in-memory test doubles (real Postgres only at runtime)",
	"/internal/adapters/inbound/http":    "the REST adapter (the inbound adapters are siblings)",
	"/internal/application/housekeeping": "the purge and sweep loops write: only cmd/api runs them",
}

// agentRepoWriteVerbs are this service's write METHODS on values an agent source can reach (the write use cases of the
// Service a reader could be mistaken for, and the unit-of-work and event-sink accessors), refused on any value like the
// fleet verbs.
var agentRepoWriteVerbs = []string{
	"DefineType", "RedefineType", "PublishTemplate", "RegisterUnit", "TakeUnitOutOfService", "ReturnUnitToService", "StartCharging",
	"EndCharging", "SubmitInspection", "SignOn", "SignOff", "EndSession", "ReportDefect", "SweepSessions", "ChangeSitePolicy",
	"ApplyLicenceGrant", "ApplyLicenceRevoke", "RecordApplied", "Claim", "UnitOfWork", "AfterCommit",
}

// agentWriteVerbAllowances maps an exact selector expression (types.ExprString) to why it is not a write. Empty unless a
// real read needs a verb name; say why in the value.
var agentWriteVerbAllowances = map[string]string{}
