package features_test

import (
	"fmt"

	"github.com/cucumber/godog"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

func (w *world) register(code, unit string, gate bool) error {
	ty, ok := w.types[code]
	if !ok {
		return fmt.Errorf("the scenario names the type %q before defining it", code)
	}
	u, err := equipment.RegisterUnit(w.tick(), unitID, "WH1", unitCodeOf(unit), ty, gate)
	if err == nil {
		w.unit = u
	}
	return w.answer(err)
}

func registerUnitSteps(sc *godog.ScenarioContext, w *world) {
	const site = `(with no policy|whose pre-use gate is on)`
	sc.Step(`^I register a "([^"]*)" unit "([^"]*)" at a site `+site+`$`, func(ty, unit, policy string) error {
		return w.register(ty, unit, policy == "whose pre-use gate is on")
	})
	sc.Step(`^a "([^"]*)" unit "([^"]*)" is registered at a site `+site+`$`, func(ty, unit, policy string) error {
		return w.register(ty, unit, policy == "whose pre-use gate is on")
	})
	sc.Step(`^I take the unit out of service for "([^"]*)"$`, func(reason string) error {
		return w.answer(w.unit.TakeOutOfService(w.tick(), equipment.OutOfServiceReason(reason)))
	})
	sc.Step(`^I return the unit to service$`, func() error { return w.returnToService(false) })
	sc.Step(`^I return the unit to service with the pre-use gate on$`, func() error { return w.returnToService(true) })
	sc.Step(`^I start charging the unit$`, func() error { return w.answer(w.unit.StartCharging(w.tick())) })
	sc.Step(`^I end charging the unit$`, func() error { return w.answer(w.unit.EndCharging(w.tick())) })
	sc.Step(`^I sign the unit on$`, func() error { return w.answer(w.unit.SignOn(w.tick(), false)) })
	sc.Step(`^a passed inspection is applied to the unit$`, func() error { return w.answer(w.unit.RecordPass(w.tick())) })
	sc.Step(`^a failed inspection is applied to the unit$`, func() error { return w.answer(w.unit.RecordFail(w.tick())) })
	sc.Step(`^the unit holds a pass$`, func() error { return w.expectPass(true) })
	sc.Step(`^the unit holds no pass$`, func() error { return w.expectPass(false) })
}

func (w *world) expectPass(want bool) error {
	if _, has := w.unit.LastPassAt(); has != want {
		return fmt.Errorf("the unit holds a pass = %v, want %v", has, want)
	}
	return nil
}

func (w *world) returnToService(gate bool) error {
	return w.answer(w.unit.ReturnToService(w.tick(), w.types[w.unit.TypeCode().String()], gate))
}

func registerOutcomeSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the command is refused as "([^"]*)"$`, w.expectRefusal)
	sc.Step(`^the unit is "([^"]*)" at version (\d+)$`, func(status string, version int) error {
		if w.err != nil && w.unit == nil {
			return fmt.Errorf("the unit was not registered: %v", w.err)
		}
		if string(w.unit.Status()) != status || int(w.unit.Version()) != version {
			return fmt.Errorf("the unit is %s at version %d, want %s at version %d", w.unit.Status(), w.unit.Version(), status, version)
		}
		return nil
	})
	sc.Step(`^the unit is out of service for "([^"]*)"$`, func(reason string) error {
		got, ok := w.unit.OutOfService()
		if !ok || string(got.Reason) != reason {
			return fmt.Errorf("the unit is out of service = %v for %q, want %q", ok, got.Reason, reason)
		}
		return nil
	})
	sc.Step(`^the unit is not out of service$`, func() error {
		if _, ok := w.unit.OutOfService(); ok {
			return fmt.Errorf("the unit is out of service")
		}
		return nil
	})
	registerEventSteps(sc, w)
}

func registerEventSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the events so far are forgotten$`, func() error {
		w.events = nil
		return nil
	})
	sc.Step(`^no event was raised$`, func() error {
		if len(w.events) != 0 {
			return fmt.Errorf("events were raised: %v", w.events)
		}
		return nil
	})
	sc.Step(`^the last event is "([^"]*)" at version (\d+)$`, func(name string, version int) error {
		if len(w.events) == 0 {
			return fmt.Errorf("no event was raised")
		}
		last := w.events[len(w.events)-1]
		got := 0
		switch e := last.(type) {
		case equipment.TypeDefined:
			got = int(e.Version)
		case equipment.UnitRegistered:
			got = int(e.Version)
		case equipment.AvailabilityChanged:
			got = int(e.Version)
		}
		if last.EventName() != name || got != version {
			return fmt.Errorf("the last event is %s at version %d, want %s at version %d", last.EventName(), got, name, version)
		}
		return nil
	})
	sc.Step(`^the last event says the status is "([^"]*)" after "([^"]*)" with reason "([^"]*)"$`, func(status, previous, reason string) error {
		if len(w.events) == 0 {
			return fmt.Errorf("no event was raised")
		}
		e, ok := w.events[len(w.events)-1].(equipment.AvailabilityChanged)
		if !ok || string(e.Status) != status || string(e.PreviousStatus) != previous || string(e.Reason) != reason {
			return fmt.Errorf("the last event is %+v, want status %s after %s with reason %q", w.events[len(w.events)-1], status, previous, reason)
		}
		return nil
	})
}
