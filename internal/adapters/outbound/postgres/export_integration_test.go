//go:build integration

package postgres

// The statements of the listings, for the plan test of the external test package to explain.
const (
	ListSessionsSQL             = listSessions
	ListSessionsAfterSQL        = listSessionsAfter
	ListActiveSessionsSQL       = listActiveSessions
	ActiveSitesSQL              = activeSites
	ActiveSessionByUnitSQL      = activeByUnit
	ActiveSessionByAssociateSQL = activeByAssociate
	ListInspectionsSQL          = listInspections
	ListInspectionsAfterSQL     = listInspectionsAfter
	ListUnitsSQL                = listUnits
	AnyUnitOfTypeSQL            = anyUnitOfType
	ListLatestTemplatesSQL      = listLatestTemplates
)

// QuerierFor is the querier a repository uses for a statement outside a unit of work, for the read-only pool test.
var QuerierFor = queryFor
