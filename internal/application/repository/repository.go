// Package repository holds the plain value types the repository ports exchange with their adapters: filters,
// keyset positions and the refusals a store gives. It declares no behaviour.
package repository

import (
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

var (
	// ErrConcurrentUpdate is returned by a Save or an Add that lost a race: the version the caller loaded is no
	// longer the stored one, or an insert met a row with the same identity. The caller may retry from a fresh load.
	ErrConcurrentUpdate = errors.New("the record was changed by someone else")
	// ErrUnitAlreadyRegistered is returned when a unit is inserted with the natural key (site, unit code) of a unit
	// that exists. The key is held for ever: units are never deleted.
	ErrUnitAlreadyRegistered = errors.New("a unit with that site and unit code is already registered")
	// ErrUnitHasActiveSession is returned when an ACTIVE session is inserted for a unit that has one: the store's
	// backstop for two sign-ons racing for one unit (a partial unique index on active sessions in a database).
	ErrUnitHasActiveSession = errors.New("the unit already has an active session")
	// ErrAssociateHasActiveSession is returned when an ACTIVE session is inserted for an associate who has one: the
	// backstop for one associate signing on to two units at once.
	ErrAssociateHasActiveSession = errors.New("the associate already has an active session")
	// ErrInvalidFilter is returned by a listing the adapter cannot serve: a non-positive limit.
	ErrInvalidFilter = errors.New("the filter cannot be served")
)

// TypeFilter narrows a listing of types. A zero field narrows nothing, except Limit, which must be positive. The
// listing is ordered by type code bytewise ascending and starts strictly after After.
type TypeFilter struct {
	Class equipment.Class
	Limit int
	After shared.TypeCode
}

// TemplateFilter pages the checklist templates: the latest version of each template id, ordered by id bytewise
// ascending and strictly after After. Limit must be positive.
type TemplateFilter struct {
	Limit int
	After shared.TemplateID
}

// UnitFilter narrows a listing of the units of one site, which must be set. A zero field narrows nothing, except
// Limit, which must be positive. The listing is ordered by unit code bytewise ascending and starts strictly after
// After.
type UnitFilter struct {
	Site     shared.SiteCode
	TypeCode shared.TypeCode
	Status   equipment.Status
	Limit    int
	After    shared.UnitCode
}

// InspectionFilter selects the inspections of one unit, newest first: ordered by recording instant descending and
// then by id descending, strictly after After. Limit must be positive.
type InspectionFilter struct {
	UnitID shared.UnitID
	Limit  int
	After  *InspectionAfter
}

// InspectionAfter is the keyset position a page of inspections starts after: the sort key of the last row of the
// previous page.
type InspectionAfter struct {
	RecordedAt time.Time
	ID         shared.InspectionID
}

// SessionFilter selects the sessions of one site, newest first: ordered by start descending and then by id
// descending, strictly after After. A zero field narrows nothing, except Site, which must be set, and Limit, which
// must be positive.
type SessionFilter struct {
	Site      shared.SiteCode
	Status    session.Status
	Associate shared.AssociateID
	UnitID    shared.UnitID
	Limit     int
	After     *SessionAfter
}

// SessionAfter is the keyset position a page of sessions starts after: the sort key of the last row of the
// previous page.
type SessionAfter struct {
	StartedAt time.Time
	ID        shared.SessionID
}

// ActiveFilter selects the ACTIVE sessions of one site that started at or before StartedAtOrBefore, oldest first
// (start ascending, then id ascending): the candidates of a sweep. Site must be set and Limit positive.
type ActiveFilter struct {
	Site              shared.SiteCode
	StartedAtOrBefore time.Time
	Limit             int
}
