package postgres

import "github.com/claudioed/equipment-management/internal/application/ports"

// Compile-time proof the pgx adapters implement the outbound ports.
var (
	_ ports.TypeRepo         = (*TypeRepo)(nil)
	_ ports.UnitRepo         = (*UnitRepo)(nil)
	_ ports.TemplateRepo     = (*TemplateRepo)(nil)
	_ ports.InspectionRepo   = (*InspectionRepo)(nil)
	_ ports.PolicyRepo       = (*PolicyRepo)(nil)
	_ ports.SessionRepo      = (*SessionRepo)(nil)
	_ ports.LicenceRepo      = (*LicenceRepo)(nil)
	_ ports.LicenceFeed      = (*LicenceFeed)(nil)
	_ ports.ProcessedEvents  = (*ProcessedEvents)(nil)
	_ ports.UnitOfWork       = (*UnitOfWork)(nil)
	_ ports.IdempotencyStore = (*IdempotencyStore)(nil)
)
