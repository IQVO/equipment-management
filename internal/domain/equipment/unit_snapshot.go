package equipment

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// UnitSnapshot is the persisted form of a Unit. The out-of-service fields are empty exactly while the status
// is not OUT_OF_SERVICE; a nil LastPassAt is no pass.
type UnitSnapshot struct {
	ID                 string
	Site               string
	Code               string
	TypeCode           string
	Status             string
	OutOfServiceReason string
	OutOfServiceSince  time.Time
	LastPassAt         *time.Time
	Version            int64
}

// Snapshot returns the persisted form of the unit. Pending events are not part of it.
func (u *Unit) Snapshot() UnitSnapshot {
	s := UnitSnapshot{
		ID: u.id.String(), Site: u.site.String(), Code: u.code.String(), TypeCode: u.typeCode.String(), Status: string(u.status),
		OutOfServiceReason: string(u.oos.Reason), OutOfServiceSince: u.oos.Since, Version: int64(u.version),
	}
	if !u.lastPass.IsZero() {
		pass := u.lastPass
		s.LastPassAt = &pass
	}
	return s
}

// RestoreUnit rebuilds a unit from its snapshot and re-checks every invariant; any broken invariant is
// ErrInvalidSnapshot (wrapping the cause when there is one). The restored unit has no pending events.
func RestoreUnit(s UnitSnapshot) (*Unit, error) {
	u := &Unit{
		id: shared.UnitID(s.ID), site: shared.SiteCode(s.Site), code: shared.UnitCode(s.Code), typeCode: shared.TypeCode(s.TypeCode),
		status: Status(s.Status), oos: OutOfService{Reason: OutOfServiceReason(s.OutOfServiceReason), Since: s.OutOfServiceSince},
		version: shared.Version(s.Version),
	}
	if s.LastPassAt != nil {
		u.lastPass = *s.LastPassAt
		if u.lastPass.IsZero() {
			return nil, ErrInvalidSnapshot
		}
	}
	if err := u.validateShape(); err != nil {
		return nil, snapshotError(err)
	}
	if !u.validLifecycle() {
		return nil, ErrInvalidSnapshot
	}
	return u, nil
}

// validLifecycle checks the fields that depend on the status.
func (u *Unit) validLifecycle() bool {
	if !u.status.Valid() || u.version < 1 {
		return false
	}
	if u.status == StatusOutOfService {
		return u.oos.Reason.Valid() && !u.oos.Since.IsZero() && u.lastPass.IsZero()
	}
	if u.oos != (OutOfService{}) {
		return false
	}
	// A unit awaiting its first pass since registration or since it left service has none.
	return u.status != StatusAwaitingInspection || u.lastPass.IsZero()
}
