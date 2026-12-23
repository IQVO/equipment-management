package equipment

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// OutOfService is why and since when a unit is out of service. It exists exactly while the status is
// OUT_OF_SERVICE.
type OutOfService struct {
	Reason OutOfServiceReason
	Since  time.Time
}

// Unit is one piece of equipment kept at a site. Its identity is the id; its natural key is the site and the
// unit code. It is the lock and the version counter of every command that concerns the unit.
type Unit struct {
	id       shared.UnitID
	site     shared.SiteCode
	code     shared.UnitCode
	typeCode shared.TypeCode
	status   Status
	oos      OutOfService // the zero value unless status is OUT_OF_SERVICE
	lastPass time.Time    // zero when the unit has no pass since it last left service
	version  shared.Version
	events   []Event
}

// RegisterUnit registers a unit of the given type at version 1 and raises UnitRegistered. The unit starts
// AWAITING_INSPECTION when the type requires a check and the site's pre-use gate is on, AVAILABLE otherwise.
func RegisterUnit(now time.Time, id shared.UnitID, site shared.SiteCode, code shared.UnitCode, t *Type, preUseGate bool) (*Unit, error) {
	if t == nil {
		return nil, ErrInvalidType
	}
	u := &Unit{id: id, site: site, code: code, typeCode: t.Code(), status: StatusAvailable, version: 1}
	if t.AwaitsInspection(preUseGate) {
		u.status = StatusAwaitingInspection
	}
	if err := u.validateShape(); err != nil {
		return nil, err
	}
	u.events = append(u.events, UnitRegistered{
		UnitID: u.id, Site: u.site, UnitCode: u.code, TypeCode: u.typeCode, Status: u.status, Version: u.version, OccurredAt: now,
	})
	return u, nil
}

// validateShape checks the identity of the unit.
func (u *Unit) validateShape() error {
	switch {
	case !u.id.Valid():
		return shared.ErrInvalidUnitID
	case !u.site.Valid():
		return shared.ErrInvalidSiteCode
	case !u.code.Valid():
		return shared.ErrInvalidUnitCode
	case !u.typeCode.Valid():
		return shared.ErrInvalidTypeCode
	}
	return nil
}

// PullEvents returns the events raised since the last call and forgets them.
func (u *Unit) PullEvents() []Event {
	events := u.events
	u.events = nil
	return events
}

// ID returns the unit id.
func (u *Unit) ID() shared.UnitID { return u.id }

// Site returns the site the unit is kept at.
func (u *Unit) Site() shared.SiteCode { return u.site }

// Code returns the unit code, unique within the site.
func (u *Unit) Code() shared.UnitCode { return u.code }

// TypeCode returns the code of the unit's type.
func (u *Unit) TypeCode() shared.TypeCode { return u.typeCode }

// Status returns the status.
func (u *Unit) Status() Status { return u.status }

// Version returns the version of the unit: one more than before for every effective command.
func (u *Unit) Version() shared.Version { return u.version }

// OutOfService returns why and since when the unit is out of service, and whether it is.
func (u *Unit) OutOfService() (OutOfService, bool) {
	return u.oos, u.status == StatusOutOfService
}

// LastPassAt returns when the unit last passed a pre-use check since it last left service, and whether it has.
func (u *Unit) LastPassAt() (time.Time, bool) { return u.lastPass, !u.lastPass.IsZero() }
