package session

import (
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
)

// Status is the closed set of states a session is in.
type Status string

const (
	// StatusActive is a session that has not ended.
	StatusActive Status = "ACTIVE"
	// StatusEnded is a session that has ended; it never changes again.
	StatusEnded Status = "ENDED"
)

// Valid reports whether the status is one of the two.
func (s Status) Valid() bool { return s == StatusActive || s == StatusEnded }

// Reason is the closed set of reasons a session ends. It is a code, never free text.
type Reason string

const (
	// ReasonOperator is the associate signing off.
	ReasonOperator Reason = "OPERATOR"
	// ReasonSupervisor is a supervisor signing the associate off.
	ReasonSupervisor Reason = "SUPERVISOR"
	// ReasonSessionExpired is the session reaching the site's cap.
	ReasonSessionExpired Reason = "SESSION_EXPIRED"
	// ReasonLicenceRevoked is the associate's licence being revoked, or no longer there, while signed on.
	ReasonLicenceRevoked Reason = "LICENCE_REVOKED"
	// ReasonLicenceExpired is the associate's licence running out while signed on.
	ReasonLicenceExpired Reason = "LICENCE_EXPIRED"
	// ReasonUnitOutOfService is the unit going out of service while signed on.
	ReasonUnitOutOfService Reason = "UNIT_OUT_OF_SERVICE"
)

// Valid reports whether the reason is one of the six.
func (r Reason) Valid() bool {
	return r.ByPerson() || r == ReasonSessionExpired || r == ReasonLicenceRevoked || r == ReasonLicenceExpired || r == ReasonUnitOutOfService
}

// ByPerson reports whether a person may name the reason when signing off: OPERATOR and SUPERVISOR. The others are
// set by the system.
func (r Reason) ByPerson() bool { return r == ReasonOperator || r == ReasonSupervisor }

// UnitStatusAfter is the status the unit is in once a session has ended for the reason: out of service when that
// is why it ended, available again otherwise.
func (r Reason) UnitStatusAfter() equipment.Status {
	if r == ReasonUnitOutOfService {
		return equipment.StatusOutOfService
	}
	return equipment.StatusAvailable
}

// ReasonForLicence is the reason a session ends when the associate's licence is no longer valid, and whether it
// ends at all: a valid licence does not end it, an expired one is LICENCE_EXPIRED, and one that is missing,
// revoked or not yet valid is LICENCE_REVOKED.
func ReasonForLicence(v licence.Verdict) (Reason, bool) {
	switch v {
	case licence.Expired:
		return ReasonLicenceExpired, true
	case licence.Missing, licence.NotYetValid:
		return ReasonLicenceRevoked, true
	}
	return "", false
}
