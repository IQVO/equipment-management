package memory_test

import (
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/testing/repocontract"
)

func TestMemoryStoreSatisfiesTheRepositoryContract(t *testing.T) {
	repocontract.Run(t, newEnv)
}

func newEnv(t *testing.T) repocontract.Env {
	t.Helper()
	s := memory.NewStore()
	return repocontract.Env{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), Processed: s.Processed(), Idempotency: s.Idempotency(), UoW: s, Events: s,
		Recorded: func(*testing.T) []string { return s.EventNames() },
	}
}
