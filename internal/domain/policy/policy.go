package policy

import (
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

const (
	// MinHours and MaxHours bound both hour settings.
	MinHours = 1
	MaxHours = 24
	// DefaultInspectionValidityHours is how long a pass keeps a unit fresh when the site says nothing.
	DefaultInspectionValidityHours = 8
	// DefaultSessionMaxHours is how long a session may last when the site says nothing.
	DefaultSessionMaxHours = 12
)

var (
	// ErrInvalidPolicy is returned when a setting is outside its range.
	ErrInvalidPolicy = errors.New("policy settings are invalid: both hour settings must be 1..24")
	// ErrLicenceFeedNotLive is returned when the licence check is turned on while the licence feed has never
	// delivered: the empty local copy would refuse every powered truck. It is retryable, the feed may start.
	ErrLicenceFeedNotLive = errors.New("the licence check cannot be turned on before the licence feed is live")
	// ErrInvalidSnapshot is returned when a stored policy breaks an invariant.
	ErrInvalidSnapshot = errors.New("stored policy breaks an invariant")
)

// Settings are the values a site chooses. The zero value is not valid: the hours have no zero.
type Settings struct {
	// LicenceCheck makes a sign-on to a type that names a licence check the associate's licence copy.
	LicenceCheck bool
	// PreUseGate makes a sign-on to a type that requires a pre-use check need a fresh pass.
	PreUseGate bool
	// InspectionValidityHours is how long a pass keeps a unit fresh, 1..24.
	InspectionValidityHours int
	// SessionMaxHours is how long a session may last before it is ended, 1..24.
	SessionMaxHours int
}

// DefaultSettings are the settings of a site with no stored policy: both switches off.
func DefaultSettings() Settings {
	return Settings{InspectionValidityHours: DefaultInspectionValidityHours, SessionMaxHours: DefaultSessionMaxHours}
}

// Valid reports whether both hour settings are inside their range.
func (s Settings) Valid() bool {
	return validHours(s.InspectionValidityHours) && validHours(s.SessionMaxHours)
}

func validHours(h int) bool { return h >= MinHours && h <= MaxHours }

// Policy is the policy of one site. Version 0 is a site that has never stored one.
type Policy struct {
	site     shared.SiteCode
	settings Settings
	version  shared.Version
}

// Default returns the policy of a site that has none: the default settings at version 0.
func Default(site shared.SiteCode) (*Policy, error) {
	if !site.Valid() {
		return nil, shared.ErrInvalidSiteCode
	}
	return &Policy{site: site, settings: DefaultSettings()}, nil
}

// Change replaces the settings. It refuses invalid settings (ErrInvalidPolicy) before anything else, then turning
// the licence check on while licenceFeedLive is false (ErrLicenceFeedNotLive: the application tells whether the
// feed has ever delivered). Settings that equal the current ones change nothing and report false; any other
// change adds one to the version. A refusal changes nothing. Nothing is published: no consumer needs the policy.
func (p *Policy) Change(s Settings, licenceFeedLive bool) (bool, error) {
	if !s.Valid() {
		return false, ErrInvalidPolicy
	}
	if s.LicenceCheck && !p.settings.LicenceCheck && !licenceFeedLive {
		return false, ErrLicenceFeedNotLive
	}
	if s == p.settings {
		return false, nil
	}
	p.settings = s
	p.version = p.version.Next()
	return true, nil
}

// Site returns the site the policy belongs to.
func (p *Policy) Site() shared.SiteCode { return p.site }

// Settings returns the current settings.
func (p *Policy) Settings() Settings { return p.settings }

// LicenceCheck reports whether a sign-on checks the associate's licence.
func (p *Policy) LicenceCheck() bool { return p.settings.LicenceCheck }

// PreUseGate reports whether a sign-on needs a fresh pre-use pass.
func (p *Policy) PreUseGate() bool { return p.settings.PreUseGate }

// InspectionValidityHours returns how long a pass keeps a unit fresh, in hours.
func (p *Policy) InspectionValidityHours() int { return p.settings.InspectionValidityHours }

// InspectionValidity returns how long a pass keeps a unit fresh.
func (p *Policy) InspectionValidity() time.Duration {
	return time.Duration(p.settings.InspectionValidityHours) * time.Hour
}

// SessionMaxHours returns how long a session may last, in hours.
func (p *Policy) SessionMaxHours() int { return p.settings.SessionMaxHours }

// SessionMax returns how long a session may last.
func (p *Policy) SessionMax() time.Duration {
	return time.Duration(p.settings.SessionMaxHours) * time.Hour
}

// Version returns the version: 0 until the first effective change.
func (p *Policy) Version() shared.Version { return p.version }
