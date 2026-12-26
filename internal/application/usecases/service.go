// Package usecases is the application layer of equipment types, units, pre-use inspections, sessions, the site policy
// and the licence copy: one Service whose methods are the commands and queries. Every command reads the clock once, runs inside one unit of work, loads the
// aggregate under lock, calls the aggregate, saves it with the version it loaded and appends the events the
// aggregate raised, in the same unit of work. A command the aggregate refuses saves nothing and appends nothing.
// Queries return views, never domain types. The locks are taken in the order of ADR 0004: licence copy, then unit,
// then session.
package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Deps are the ports a Service drives.
type Deps struct {
	Types       ports.TypeRepo
	Units       ports.UnitRepo
	Templates   ports.TemplateRepo
	Inspections ports.InspectionRepo
	Policies    ports.PolicyRepo
	Sessions    ports.SessionRepo
	Licences    ports.LicenceRepo
	Feed        ports.LicenceFeed
	UoW         ports.UnitOfWork
	Clock       ports.Clock
	Ids         ports.IDGenerator
	Events      ports.EventSink
	Metrics     ports.BusinessMetrics // nil counts nothing
}

// Service holds the use cases.
type Service struct{ d Deps }

// NewService returns a Service over the ports.
func NewService(d Deps) *Service { return &Service{d: d} }

// Outcomes of the business counters.
const (
	outcomeAccepted  = "accepted"
	outcomeUnchanged = "unchanged"
	outcomePass      = "pass"
	outcomeFail      = "fail"
	outcomeRejected  = "rejected"
	outcomeError     = "error"
)

// refusal is the outcome and reason of a command that answered err: the problem's slug for a refusal the use cases
// know, else an error with no reason.
func refusal(err error) (outcome, reason string) {
	if p, ok := Describe(err); ok {
		return outcomeRejected, p.Slug
	}
	return outcomeError, ""
}

// inUnit reads the clock once and runs fn inside one unit of work with that time.
func (s *Service) inUnit(ctx context.Context, fn func(ctx context.Context, now time.Time) error) error {
	now := s.d.Clock.Now()
	return s.d.UoW.Do(ctx, func(ctx context.Context) error { return fn(ctx, now) })
}

// policyOf returns the policy of the site: the stored one, or the default of a site that never stored one.
func (s *Service) policyOf(ctx context.Context, site shared.SiteCode) (*policy.Policy, error) {
	p, err := s.d.Policies.Get(ctx, site)
	if errors.Is(err, ports.ErrNotFound) {
		return policy.Default(site)
	}
	return p, err
}

// eventsOf converts the events an aggregate raised to the outbox's type.
func eventsOf[E ports.Event](evs []E) []ports.Event {
	out := make([]ports.Event, len(evs))
	for i, e := range evs {
		out[i] = e
	}
	return out
}

// notFound adds what was asked for to a ports.ErrNotFound; any other error passes through.
func notFound(err error, what string) error {
	if errors.Is(err, ports.ErrNotFound) {
		return fmt.Errorf("%s: %w", what, ports.ErrNotFound)
	}
	return err
}
