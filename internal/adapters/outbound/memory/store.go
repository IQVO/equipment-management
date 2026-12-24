// Package memory is the in-memory twin of every outbound port. It exists for tests only: a runtime binary never
// wires it (the architecture fitness test forbids cmd/** from importing it) and the fleet runs on real Postgres. It
// is held to the same repository contract suite as the Postgres adapter, so it enforces the same rules: the
// version guard, the natural key, the keyset order and the snapshot round trip. Its unit of work snapshots the
// state and restores it when the function fails or panics, so rollback is real.
package memory

import (
	"context"
	"sync"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/policy"
)

type unitKey struct{ site, code string }

type templateKey struct {
	id      string
	version int
}

type state struct {
	types       map[string]equipment.TypeSnapshot
	units       map[string]equipment.UnitSnapshot
	unitsByKey  map[unitKey]string
	templates   map[templateKey]inspection.TemplateSnapshot
	inspections map[string]inspection.InspectionSnapshot
	policies    map[string]policy.Snapshot
	events      []ports.Event
}

func newState() state {
	return state{
		types: map[string]equipment.TypeSnapshot{}, units: map[string]equipment.UnitSnapshot{}, unitsByKey: map[unitKey]string{},
		templates: map[templateKey]inspection.TemplateSnapshot{}, inspections: map[string]inspection.InspectionSnapshot{},
		policies: map[string]policy.Snapshot{},
	}
}

// clone copies the maps; the rows are values that are never mutated in place.
func (s state) clone() state {
	c := newState()
	for k, v := range s.types {
		c.types[k] = v
	}
	for k, v := range s.units {
		c.units[k] = v
	}
	for k, v := range s.unitsByKey {
		c.unitsByKey[k] = v
	}
	for k, v := range s.templates {
		c.templates[k] = v
	}
	for k, v := range s.inspections {
		c.inspections[k] = v
	}
	for k, v := range s.policies {
		c.policies[k] = v
	}
	c.events = append([]ports.Event(nil), s.events...)
	return c
}

// Store implements every outbound port in memory: the repositories (Types, Units, Templates, Inspections,
// Policies), the unit of work (Do) and the event sink (Append).
type Store struct {
	mu sync.Mutex
	st state
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{st: newState()} }

type txKey struct{}

// Do implements ports.UnitOfWork: it serialises units of work, joins an open one carried in ctx and restores the
// snapshot taken at the start when fn fails or panics (a panic goes on to the caller after the restore).
func (s *Store) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if ctx.Value(txKey{}) != nil {
		return fn(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.st.clone()
	committed := false
	defer func() {
		if !committed {
			s.st = before
		}
	}()
	if err := fn(context.WithValue(ctx, txKey{}, true)); err != nil {
		return err
	}
	committed = true
	return nil
}

// locked runs f under the store lock unless a unit of work already holds it.
func (s *Store) locked(ctx context.Context, f func()) {
	if ctx.Value(txKey{}) == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	f()
}

// Append implements ports.EventSink: it records the events in order. The outbox adapter of a later change encodes
// them; the twin keeps the values so a test reads exactly what a use case handed over.
func (s *Store) Append(ctx context.Context, evs ...ports.Event) error {
	s.locked(ctx, func() { s.st.events = append(s.st.events, evs...) })
	return nil
}

// Appended returns the events appended and committed so far, in order.
func (s *Store) Appended() []ports.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ports.Event(nil), s.st.events...)
}

// EventNames returns the names of the events appended and committed so far, in order.
func (s *Store) EventNames() []string {
	events := s.Appended()
	names := make([]string, 0, len(events))
	for _, e := range events {
		names = append(names, e.EventName())
	}
	return names
}
