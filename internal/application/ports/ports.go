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
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// ErrNotFound is the typed miss every Get port returns: the requested record does not exist. errors.Is is the test;
// the use cases wrap it with the key that was asked for.
var ErrNotFound = errors.New("ports: not found")

// Event is a domain event handed to the outbox. Every event of the equipment, inspection and session packages
// answers EventName; the outbox writer type-switches on the concrete value to encode it.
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
	// ListLatest returns at most f.Limit templates, the highest published version of each id, ordered by template
	// id bytewise ascending and strictly after f.After. A non-positive limit is repository.ErrInvalidFilter.
	ListLatest(ctx context.Context, f repository.TemplateFilter) ([]*inspection.Template, error)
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

// SessionRepo persists Session aggregates by id. At most one ACTIVE session exists per unit and per associate: the
// store enforces both as the backstop of the sign-on's decision. Inside a UnitOfWork it joins the transaction
// carried in ctx.
type SessionRepo interface {
	// Save inserts the session when expectedVersion is 0, else updates it only when the stored version is
	// expectedVersion. A stale version, or an insert of an id that exists, is repository.ErrConcurrentUpdate. An
	// insert of an ACTIVE session for a unit that has one is repository.ErrUnitHasActiveSession, and for an
	// associate who has one repository.ErrAssociateHasActiveSession (the unit is checked first). Pending events
	// are not saved.
	Save(ctx context.Context, s *session.Session, expectedVersion int64) error
	// Get returns the session, or ErrNotFound.
	Get(ctx context.Context, id shared.SessionID) (*session.Session, error)
	// GetForUpdate is Get with a row lock held until the unit of work ends.
	GetForUpdate(ctx context.Context, id shared.SessionID) (*session.Session, error)
	// ActiveByUnit returns the ACTIVE session on the unit, or ErrNotFound.
	ActiveByUnit(ctx context.Context, unit shared.UnitID) (*session.Session, error)
	// ActiveByUnitForUpdate is ActiveByUnit with a row lock held until the unit of work ends.
	ActiveByUnitForUpdate(ctx context.Context, unit shared.UnitID) (*session.Session, error)
	// ActiveByAssociate returns the ACTIVE session of the associate, on whichever unit, or ErrNotFound.
	ActiveByAssociate(ctx context.Context, associate shared.AssociateID) (*session.Session, error)
	// List returns at most f.Limit sessions of f.Site matching the filter, newest first, strictly after f.After.
	// A non-positive limit or no site is repository.ErrInvalidFilter.
	List(ctx context.Context, f repository.SessionFilter) ([]*session.Session, error)
	// ListActive returns at most f.Limit ACTIVE sessions of f.Site that started at or before f.StartedAtOrBefore,
	// oldest first. A non-positive limit or no site is repository.ErrInvalidFilter.
	ListActive(ctx context.Context, f repository.ActiveFilter) ([]*session.Session, error)
	// ActiveSites returns the sites that have at least one ACTIVE session, in ascending bytewise order.
	ActiveSites(ctx context.Context) ([]shared.SiteCode, error)
	// CountActive returns how many ACTIVE sessions exist, at every site.
	CountActive(ctx context.Context) (int, error)
}

// LicenceRepo persists the local copy of the licences, one standing per (associate, qualification). The version of a
// standing is the producer's, not a counter this store keeps. Inside a UnitOfWork it joins the transaction carried
// in ctx.
type LicenceRepo interface {
	// Get returns the standing, or ErrNotFound.
	Get(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error)
	// GetForShare is Get with a share lock held until the unit of work ends: a sign-on reads the licence without
	// letting a revoke commit between its read and its own commit. A key with no row has nothing to lock; a store
	// that locks gaps may.
	GetForShare(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error)
	// GetForUpdate is Get with a row lock held until the unit of work ends: the application of a grant or a revoke.
	GetForUpdate(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error)
	// Save inserts the standing when expectedVersion is 0, else replaces it only when the stored version is
	// expectedVersion. A stale version, or an insert over a key that has a row, is repository.ErrConcurrentUpdate.
	Save(ctx context.Context, s *licence.Standing, expectedVersion int64) error
}

// LicenceFeed is what this context knows about the licence feed as a whole: whether it ever delivered. There is one
// feed, so one record.
type LicenceFeed interface {
	// LastAppliedAt returns when the feed last changed the copy, and false when it never has.
	LastAppliedAt(ctx context.Context) (time.Time, bool, error)
	// RecordApplied notes that the feed changed the copy at the instant. It only moves forward: an earlier instant
	// than the stored one leaves it as it is.
	RecordApplied(ctx context.Context, at time.Time) error
}

// ProcessedEvents remembers which consumed events were applied, so a redelivered one is applied once. The consumer
// of a later change claims inside the same unit of work as the effect.
type ProcessedEvents interface {
	// Claim records the event id and reports whether it was new. A second claim of an id answers false, and
	// the claim of an id commits or rolls back with the unit of work it was made in.
	Claim(ctx context.Context, eventID string, at time.Time) (first bool, err error)
}

// IdempotencyStore keeps the answers of requests made with an Idempotency-Key for
// repository.IdempotencyWindow. Inside a UnitOfWork it joins the transaction carried in ctx, so an answer commits or
// rolls back with the writes it answers. Its row is never one of the locks of ADR 0004: it is read first and written
// last in a request, and nothing waits for a licence, unit or session row while it holds one (ADR 0009).
type IdempotencyStore interface {
	// Lookup returns the answer stored under key that is still inside the window at now, or found=false (a missing
	// key and an expired one read the same).
	Lookup(ctx context.Context, key string, now time.Time) (rec repository.IdempotencyRecord, found bool, err error)
	// Save stores rec unless the key already holds an answer inside the window at rec.CreatedAt: the first writer
	// wins and a later Save of the same key changes nothing. An expired answer is replaced.
	Save(ctx context.Context, rec repository.IdempotencyRecord) error
	// Purge deletes at most limit answers created strictly before cutoff, oldest first, and returns how many it
	// deleted. A limit below 1 is repository.ErrInvalidPurgeLimit. It is one bounded batch, never one unbounded
	// delete: the caller loops.
	Purge(ctx context.Context, cutoff time.Time, limit int) (int, error)
}

// OutboxRetention deletes the outbox rows that were published long enough ago.
type OutboxRetention interface {
	// PurgePublished deletes at most limit published rows whose publication is strictly before cutoff, oldest first,
	// and returns how many it deleted. A row not yet published is never deleted. A limit below 1 is
	// repository.ErrInvalidPurgeLimit. It is one bounded batch: the caller loops.
	PurgePublished(ctx context.Context, cutoff time.Time, limit int) (int, error)
}

// UnitOfWork runs fn as ONE atomic unit: every port call fn makes with the ctx it is handed commits together when
// fn returns nil, or rolls back together (saved rows and appended events) when fn returns an error or panics. The
// error fn returns is returned unchanged; a panic goes on to the caller after the rollback.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// BusinessMetrics counts what the floor did. outcome and reason come from fixed sets, never from a request's values.
type BusinessMetrics interface {
	SignOn(ctx context.Context, outcome, reason string)
	Inspection(ctx context.Context, outcome, reason string)
}

// Clock is the service's notion of "now"; the domain never reads a clock.
type Clock interface {
	Now() time.Time
}

// IDGenerator mints the ids this context owns: UUID v7, lower case.
type IDGenerator interface {
	NewUnitID() shared.UnitID
	NewInspectionID() shared.InspectionID
	NewSessionID() shared.SessionID
}

// EventSink is the outbox port: it takes the domain events an aggregate raised. The use cases call it inside the
// unit of work, after the save succeeded, so the aggregate and its events commit or roll back together. The
// Postgres adapter (OutboxWriter) encodes the events as CloudEvents into the outbox table of the same transaction; this
// layer never writes to Kafka.
type EventSink interface {
	Append(ctx context.Context, events ...Event) error
}
