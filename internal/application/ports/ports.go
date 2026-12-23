// Package ports declares the application's outbound ports: the interfaces the use cases drive and the outbound
// adapters (Postgres, the transactional outbox, the system clock, the in-memory twin used by tests) implement. The
// package holds interfaces and the ErrNotFound sentinel only; the architecture fitness test enforces
// interfaces-only here. The value types and refusals the signatures need live in internal/application/repository,
// the read DTOs in internal/application/views.
package ports

import (
	"context"
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// ErrNotFound is the typed miss every Get port returns: the requested record does not exist. errors.Is is the test;
// the use cases wrap it with the key that was asked for.
var ErrNotFound = errors.New("ports: not found")

// Event is a domain event handed to the outbox. Every event of the equipment, inspection and session packages
// answers EventName; the outbox adapter of a later change type-switches on the concrete value to encode it.
type Event interface {
	EventName() string
}

// TypeRepo persists Type aggregates by code. Inside a UnitOfWork it joins the transaction carried in ctx.
type TypeRepo interface {
	// Save inserts the type when expectedVersion is 0, else updates it only when the stored version is
	// expectedVersion. A stale version, or an insert of a code that exists, is repository.ErrConcurrentUpdate.
	// Pending events are not saved.
	Save(ctx context.Context, t *equipment.Type, expectedVersion int64) error
	// Get returns the type, or ErrNotFound.
	Get(ctx context.Context, code shared.TypeCode) (*equipment.Type, error)
	// GetForUpdate is Get with a row lock held until the unit of work ends: a command that changes the type.
	GetForUpdate(ctx context.Context, code shared.TypeCode) (*equipment.Type, error)
	// GetForShare is Get with a share lock held until the unit of work ends: a command that registers a unit
	// waits for a change of the type that is in progress, and a change of the type waits for it.
	GetForShare(ctx context.Context, code shared.TypeCode) (*equipment.Type, error)
	// List returns at most f.Limit types matching the filter, ordered by code bytewise ascending and strictly
	// after f.After. A non-positive limit is repository.ErrInvalidFilter.
	List(ctx context.Context, f repository.TypeFilter) ([]*equipment.Type, error)
}

// UnitRepo persists Unit aggregates by id. The natural key (site, unit code) is unique across every unit and is
// held for ever. Inside a UnitOfWork it joins the transaction carried in ctx.
type UnitRepo interface {
	// Save inserts the unit when expectedVersion is 0, else updates it only when the stored version is
	// expectedVersion. A stale version, or an insert of an id that exists, is repository.ErrConcurrentUpdate; a
	// second unit with the natural key of another is repository.ErrUnitAlreadyRegistered. Pending events are not
	// saved.
	Save(ctx context.Context, u *equipment.Unit, expectedVersion int64) error
	// Get returns the unit, or ErrNotFound.
	Get(ctx context.Context, id shared.UnitID) (*equipment.Unit, error)
	// GetForUpdate is Get with a row lock held until the unit of work ends.
	GetForUpdate(ctx context.Context, id shared.UnitID) (*equipment.Unit, error)
	// GetByKey returns the unit of the site with the code, or ErrNotFound.
	GetByKey(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (*equipment.Unit, error)
	// GetByKeyForUpdate is GetByKey with a row lock held until the unit of work ends.
	GetByKeyForUpdate(ctx context.Context, site shared.SiteCode, code shared.UnitCode) (*equipment.Unit, error)
	// List returns at most f.Limit units of f.Site matching the filter, ordered by unit code bytewise ascending
	// and strictly after f.After. A non-positive limit or no site is repository.ErrInvalidFilter.
	List(ctx context.Context, f repository.UnitFilter) ([]*equipment.Unit, error)
	// AnyOfType reports whether a unit of the type exists at any site.
	AnyOfType(ctx context.Context, code shared.TypeCode) (bool, error)
}

// TemplateRepo stores checklist template versions. A published (id, version) never changes, so there is no update.
type TemplateRepo interface {
	// Add inserts the template. A (id, version) that exists is repository.ErrConcurrentUpdate: the caller read
	// before the other publisher committed and may retry.
	Add(ctx context.Context, t *inspection.Template) error
	// Get returns the version of the template, or ErrNotFound.
	Get(ctx context.Context, id shared.TemplateID, version int) (*inspection.Template, error)
	// Latest returns the highest published version of the template, or ErrNotFound.
	Latest(ctx context.Context, id shared.TemplateID) (*inspection.Template, error)
}

// InspectionRepo stores pre-use inspections. It is append-only: an inspection is a record and there is no update.
type InspectionRepo interface {
	// Add inserts the inspection. An id that exists is repository.ErrConcurrentUpdate.
	Add(ctx context.Context, i *inspection.PreUseInspection) error
	// Get returns the inspection, or ErrNotFound.
	Get(ctx context.Context, id shared.InspectionID) (*inspection.PreUseInspection, error)
	// ListByUnit returns at most f.Limit inspections of the unit, newest first (recording instant descending, then
	// id descending) and strictly after f.After. A non-positive limit is repository.ErrInvalidFilter.
	ListByUnit(ctx context.Context, f repository.InspectionFilter) ([]*inspection.PreUseInspection, error)
}

// PolicyRepo persists the Policy of a site. A site with no stored policy has none: Get answers ErrNotFound and the
// use cases fall back to policy.Default.
type PolicyRepo interface {
	// Get returns the stored policy of the site, or ErrNotFound.
	Get(ctx context.Context, site shared.SiteCode) (*policy.Policy, error)
	// Save inserts the policy when expectedVersion is 0, else updates it only when the stored version is
	// expectedVersion; a stale version, or an insert over a stored policy, is repository.ErrConcurrentUpdate.
	Save(ctx context.Context, p *policy.Policy, expectedVersion int64) error
}

// UnitOfWork runs fn as ONE atomic unit: every port call fn makes with the ctx it is handed commits together when
// fn returns nil, or rolls back together (saved rows and appended events) when fn returns an error or panics. The
// error fn returns is returned unchanged; a panic goes on to the caller after the rollback.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Clock is the service's notion of "now"; the domain never reads a clock.
type Clock interface {
	Now() time.Time
}

// IDGenerator mints the ids this context owns: UUID v7, lower case.
type IDGenerator interface {
	NewUnitID() shared.UnitID
	NewInspectionID() shared.InspectionID
}

// EventSink is the outbox port: it takes the domain events an aggregate raised. The use cases call it inside the
// unit of work, after the save succeeded, so the aggregate and its events commit or roll back together. The
// adapter of a later change encodes the events as CloudEvents into the outbox table of the same transaction; this
// layer never writes to Kafka.
type EventSink interface {
	Append(ctx context.Context, events ...Event) error
}
