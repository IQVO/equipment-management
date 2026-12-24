// Package repository holds the plain value types the repository ports exchange with their adapters: filters,
// keyset positions and the refusals a store gives. It declares no behaviour.
package repository

import (
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

var (
	// ErrConcurrentUpdate is returned by a Save or an Add that lost a race: the version the caller loaded is no
	// longer the stored one, or an insert met a row with the same identity. The caller may retry from a fresh load.
	ErrConcurrentUpdate = errors.New("the record was changed by someone else")
	// ErrUnitAlreadyRegistered is returned when a unit is inserted with the natural key (site, unit code) of a unit
	// that exists. The key is held for ever: units are never deleted.
	ErrUnitAlreadyRegistered = errors.New("a unit with that site and unit code is already registered")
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
