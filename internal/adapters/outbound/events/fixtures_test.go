package events_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// t0 is the instant the fixtures start at: every event of the scenario is raised at a whole second after it.
var t0 = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

// world is the application layer over the in-memory twin: the events the tests encode are the ones the real use cases
// hand to the sink, never values written by hand.
type world struct {
	t     *testing.T
	svc   *usecases.Service
	store *memory.Store
	clock *memory.FixedClock
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s, clock := memory.NewStore(), memory.NewFixedClock(t0)
	svc := usecases.NewService(usecases.Deps{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), UoW: s, Clock: clock, Ids: memory.NewSeqIds(), Events: s,
	})
	return &world{t: t, svc: svc, store: s, clock: clock}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// step moves the clock one second and returns the events the command appended, in the order it appended them.
func (w *world) step(command func(ctx context.Context)) []ports.Event {
	w.t.Helper()
	w.clock.Advance(time.Second)
	before := len(w.store.Appended())
	command(context.Background())
	return w.store.Appended()[before:]
}

// named is one event of the scenario with the name of its golden file.
type named struct {
	name string
	ev   ports.Event
}

// scenario runs the commands that raise every kind of event, and the same event in its other shapes, and returns the
// events by golden name, in the order they were raised, plus the events of each command (the commands that raise
// several).
type scenario struct {
	events   []named
	commands [][]ports.Event
}

func (s *scenario) take(evs []ports.Event, names ...string) {
	if len(evs) != len(names) {
		panic("a command raised another number of events than the scenario names")
	}
	s.commands = append(s.commands, evs)
	for i, n := range names {
		if n != "" {
			s.events = append(s.events, named{name: n, ev: evs[i]})
		}
	}
}

func (s *scenario) get(name string) ports.Event {
	for _, n := range s.events {
		if n.name == name {
			return n.ev
		}
	}
	panic("no event named " + name)
}

const (
	site      = "WH1"
	truck     = "RT-01"
	otherUnit = "RT-02"
	station   = "S-12"
)

func newScenario(t *testing.T) *scenario {
	t.Helper()
	w, s := newWorld(t), &scenario{}
	items := []usecases.ItemInput{
		{Code: "brakes", Text: "Brakes hold", Required: true}, {Code: "horn", Text: "Horn sounds", Required: true},
		{Code: "mirror", Text: "Mirror is clean", AllowNotApplicable: true},
	}
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: "reach-truck-daily", Version: 1, Title: "Reach truck, daily", Items: items})
		check(t, err)
	}))
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.DefineType(ctx, usecases.TypeInput{
			Code: "reach-truck", Name: "Reach truck", Class: "POWERED_TRUCK", Capabilities: []string{"hu:pallet", "access:LIFT_HIGH"},
			MaxLoadKg: 1600, MaxLiftHeightDm: 95, Positions: 2, LicenceQualification: "reach-truck-licence", RequiresPreUseCheck: true,
			ChecklistTemplateID: "reach-truck-daily", ChecklistTemplateVersion: 1,
		})
		check(t, err)
	}), "type_defined")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.DefineType(ctx, usecases.TypeInput{Code: "scanner", Name: "Handheld scanner", Class: "DEVICE"})
		check(t, err)
	}), "type_defined_minimal")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.RegisterUnit(ctx, site, truck, "reach-truck")
		check(t, err)
	}), "unit_registered")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.RegisterUnit(ctx, site, otherUnit, "reach-truck")
		check(t, err)
	}), "")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{
			Site: site, UnitCode: truck, AssociateID: "A-100", TemplateVersion: 1,
			Answers: map[string]string{"brakes": "OK", "horn": "OK", "mirror": "NOT_APPLICABLE"},
		})
		check(t, err)
	}), "inspection_pass")
	var sessionID string
	s.take(w.step(func(ctx context.Context) {
		v, err := w.svc.SignOn(ctx, usecases.SignOnInput{Site: site, UnitCode: truck, AssociateID: "A-100", StationID: station})
		check(t, err)
		sessionID = v.Session.ID
	}), "signed_on", "availability_changed_in_use")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.SignOff(ctx, sessionID, "OPERATOR")
		check(t, err)
	}), "signed_off", "availability_changed_available")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.SignOn(ctx, usecases.SignOnInput{Site: site, UnitCode: truck, AssociateID: "A-101"})
		check(t, err)
	}), "signed_on_without_station", "")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.ReportDefect(ctx, site, truck)
		check(t, err)
	}), "signed_off_unit_out_of_service", "availability_changed_out_of_service")
	s.take(w.step(func(ctx context.Context) {
		_, err := w.svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{
			Site: site, UnitCode: otherUnit, AssociateID: "A-102", TemplateVersion: 1,
			Answers: map[string]string{"brakes": "DEFECT", "horn": "OK", "mirror": "OK"},
		})
		check(t, err)
	}), "inspection_fail", "")
	return s
}
