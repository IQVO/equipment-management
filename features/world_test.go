package features_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// refusals maps the name a scenario uses to the error the domain returns.
var refusals = map[string]error{
	"invalid-type":           equipment.ErrInvalidType,
	"invalid-capability":     equipment.ErrInvalidCapabilities,
	"invalid-limits":         equipment.ErrInvalidLimits,
	"no-change":              equipment.ErrNoChange,
	"type-has-units":         equipment.ErrTypeHasUnits,
	"invalid-reason":         equipment.ErrInvalidReason,
	"already-out-of-service": equipment.ErrAlreadyOutOfService,
	"not-out-of-service":     equipment.ErrNotOutOfService,
	"illegal-transition":     equipment.ErrIllegalTransition,
}

const unitID = "0194f3c2-7b1a-7c3e-8a5d-1234567890ab"

// world is the per-scenario state: the types defined, the unit under test, the answer of the last command and
// the events raised since they were last forgotten.
type world struct {
	now    time.Time
	types  map[string]*equipment.Type
	ty     *equipment.Type // the type the scenario is working on
	unit   *equipment.Unit
	err    error
	events []equipment.Event
}

func newWorld() *world {
	return &world{now: time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC), types: map[string]*equipment.Type{}}
}

// tick moves the scenario clock on, so every command has its own instant.
func (w *world) tick() time.Time {
	w.now = w.now.Add(time.Minute)
	return w.now
}

// collect gathers the events the type and the unit raised.
func (w *world) collect() {
	if w.ty != nil {
		w.events = append(w.events, w.ty.PullEvents()...)
	}
	if w.unit != nil {
		w.events = append(w.events, w.unit.PullEvents()...)
	}
}

// answer records the outcome of a command and collects its events.
func (w *world) answer(err error) error {
	w.err = err
	w.collect()
	return nil
}

func (w *world) expectRefusal(name string) error {
	want, ok := refusals[name]
	if !ok {
		return fmt.Errorf("the scenario names an unknown refusal %q", name)
	}
	if !errors.Is(w.err, want) {
		return fmt.Errorf("the command was answered with %v, want %q (%v)", w.err, name, want)
	}
	return nil
}

func unitCodeOf(s string) shared.UnitCode { return shared.UnitCode(s) }
