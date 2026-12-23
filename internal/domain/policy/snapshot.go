package policy

import "github.com/claudioed/equipment-management/internal/domain/shared"

// Snapshot is the persisted form of a Policy.
type Snapshot struct {
	Site                    string
	LicenceCheck            bool
	PreUseGate              bool
	InspectionValidityHours int
	SessionMaxHours         int
	Version                 int64
}

// Snapshot returns the persisted form of the policy.
func (p *Policy) Snapshot() Snapshot {
	return Snapshot{
		Site: p.site.String(), LicenceCheck: p.settings.LicenceCheck, PreUseGate: p.settings.PreUseGate,
		InspectionValidityHours: p.settings.InspectionValidityHours, SessionMaxHours: p.settings.SessionMaxHours, Version: int64(p.version),
	}
}

// Restore rebuilds a policy from its snapshot and re-checks every invariant: a valid site, hours inside their
// range, a version of 0 or more, and the defaults while the version is 0 (a policy never stored has nothing else).
// A broken invariant is ErrInvalidSnapshot.
func Restore(s Snapshot) (*Policy, error) {
	p := &Policy{
		site:     shared.SiteCode(s.Site),
		settings: Settings{LicenceCheck: s.LicenceCheck, PreUseGate: s.PreUseGate, InspectionValidityHours: s.InspectionValidityHours, SessionMaxHours: s.SessionMaxHours},
		version:  shared.Version(s.Version),
	}
	if !p.site.Valid() || !p.settings.Valid() || p.version < 0 || (p.version == 0 && p.settings != DefaultSettings()) {
		return nil, ErrInvalidSnapshot
	}
	return p, nil
}
