package usecases_test

import (
	"context"
	"errors"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// A store that fails is not a refusal: whatever port call fails, in whichever order a command makes them, the command
// answers that very error, appends nothing and leaves the state it started from. The test fails the Nth port call of
// a command for every N the command makes, then runs the command again to prove it left nothing behind.

var errInjected = errors.New("the store failed")

type injector struct {
	failAt, calls int
}

func (i *injector) hit() error {
	i.calls++
	if i.calls == i.failAt {
		return errInjected
	}
	return nil
}

type faultyTypes struct {
	ports.TypeRepo
	inj *injector
}

func (r faultyTypes) Save(ctx context.Context, t *equipment.Type, v int64) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.TypeRepo.Save(ctx, t, v)
}

func (r faultyTypes) Get(ctx context.Context, c shared.TypeCode) (*equipment.Type, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.TypeRepo.Get(ctx, c)
}

func (r faultyTypes) GetForUpdate(ctx context.Context, c shared.TypeCode) (*equipment.Type, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.TypeRepo.GetForUpdate(ctx, c)
}

func (r faultyTypes) GetForShare(ctx context.Context, c shared.TypeCode) (*equipment.Type, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.TypeRepo.GetForShare(ctx, c)
}

func (r faultyTypes) List(ctx context.Context, f repository.TypeFilter) ([]*equipment.Type, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.TypeRepo.List(ctx, f)
}

type faultyUnits struct {
	ports.UnitRepo
	inj *injector
}

func (r faultyUnits) Save(ctx context.Context, u *equipment.Unit, v int64) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.UnitRepo.Save(ctx, u, v)
}

func (r faultyUnits) GetByKey(ctx context.Context, s shared.SiteCode, c shared.UnitCode) (*equipment.Unit, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.UnitRepo.GetByKey(ctx, s, c)
}

func (r faultyUnits) GetByKeyForUpdate(ctx context.Context, s shared.SiteCode, c shared.UnitCode) (*equipment.Unit, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.UnitRepo.GetByKeyForUpdate(ctx, s, c)
}

func (r faultyUnits) List(ctx context.Context, f repository.UnitFilter) ([]*equipment.Unit, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.UnitRepo.List(ctx, f)
}

func (r faultyUnits) AnyOfType(ctx context.Context, c shared.TypeCode) (bool, error) {
	if err := r.inj.hit(); err != nil {
		return false, err
	}
	return r.UnitRepo.AnyOfType(ctx, c)
}

type faultyTemplates struct {
	ports.TemplateRepo
	inj *injector
}

func (r faultyTemplates) Add(ctx context.Context, t *inspection.Template) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.TemplateRepo.Add(ctx, t)
}

func (r faultyTemplates) Get(ctx context.Context, id shared.TemplateID, v int) (*inspection.Template, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.TemplateRepo.Get(ctx, id, v)
}

func (r faultyTemplates) Latest(ctx context.Context, id shared.TemplateID) (*inspection.Template, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.TemplateRepo.Latest(ctx, id)
}

type faultyInspections struct {
	ports.InspectionRepo
	inj *injector
}

func (r faultyInspections) Add(ctx context.Context, i *inspection.PreUseInspection) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.InspectionRepo.Add(ctx, i)
}

func (r faultyInspections) Get(ctx context.Context, id shared.InspectionID) (*inspection.PreUseInspection, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.InspectionRepo.Get(ctx, id)
}

func (r faultyInspections) ListByUnit(ctx context.Context, f repository.InspectionFilter) ([]*inspection.PreUseInspection, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.InspectionRepo.ListByUnit(ctx, f)
}

type faultyPolicies struct {
	ports.PolicyRepo
	inj *injector
}

func (r faultyPolicies) Get(ctx context.Context, s shared.SiteCode) (*policy.Policy, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.PolicyRepo.Get(ctx, s)
}

type faultySink struct {
	ports.EventSink
	inj *injector
}

func (r faultySink) Append(ctx context.Context, evs ...ports.Event) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.EventSink.Append(ctx, evs...)
}

// faulty builds the service over a twin whose every port call goes through the injector. The store the fixture
// holds is the twin itself, so a test reads and seeds it without being counted.
func faulty(t *testing.T) (*fixture, *injector) {
	t.Helper()
	inj := &injector{}
	s, clock, ids := memory.NewStore(), memory.NewFixedClock(t0), memory.NewSeqIds()
	svc := usecases.NewService(usecases.Deps{
		Types: faultyTypes{s.Types(), inj}, Units: faultyUnits{s.Units(), inj}, Templates: faultyTemplates{s.Templates(), inj},
		Inspections: faultyInspections{s.Inspections(), inj}, Policies: faultyPolicies{s.Policies(), inj}, UoW: s, Clock: clock, Ids: ids,
		Events: faultySink{s, inj},
	})
	return &fixture{t: t, svc: svc, store: s, clock: clock, ids: ids}, inj
}

func TestAFailingStoreFailsTheCommandWholeAtEveryStep(t *testing.T) {
	ctx := context.Background()
	answers := map[string]string{"horn": "OK", "brakes": "OK"}
	failed := map[string]string{"horn": "DEFECT", "brakes": "OK"}
	submit := func(f *fixture, a map[string]string) error {
		_, err := f.svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{Site: site, UnitCode: "RT-01", AssociateID: "A-7", TemplateVersion: 1, Answers: a})
		return err
	}
	withUnit := func(f *fixture) { f.withTruckType(); f.register("RT-01", "reach-truck") }
	renamed := truckInput(1)
	renamed.Name = "Renamed"
	for _, c := range []struct {
		name   string
		setup  func(f *fixture)
		action func(f *fixture) error
	}{
		{"define a type", func(f *fixture) { _, _ = f.svc.PublishTemplate(ctx, checklist(1)) }, func(f *fixture) error { _, err := f.svc.DefineType(ctx, truckInput(1)); return err }},
		{"redefine a type", func(f *fixture) { f.withTruckType() }, func(f *fixture) error { _, err := f.svc.RedefineType(ctx, renamed, 1); return err }},
		{"register a unit", func(f *fixture) { f.withTruckType() }, func(f *fixture) error { _, err := f.svc.RegisterUnit(ctx, site, "RT-01", "reach-truck"); return err }},
		{"take out of service", withUnit, func(f *fixture) error { _, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR"); return err }},
		{"return to service", func(f *fixture) { withUnit(f); _, _ = f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR") }, func(f *fixture) error { _, err := f.svc.ReturnUnitToService(ctx, site, "RT-01"); return err }},
		{"start charging", withUnit, func(f *fixture) error { _, err := f.svc.StartCharging(ctx, site, "RT-01"); return err }},
		{"submit a pass", withUnit, func(f *fixture) error { return submit(f, answers) }},
		{"submit a fail", withUnit, func(f *fixture) error { return submit(f, failed) }},
		{"publish a version", func(f *fixture) {}, func(f *fixture) error { _, err := f.svc.PublishTemplate(ctx, checklist(1)); return err }},
		{"publish a repeat", func(f *fixture) { _, _ = f.svc.PublishTemplate(ctx, checklist(1)) }, func(f *fixture) error { _, err := f.svc.PublishTemplate(ctx, checklist(1)); return err }},
		{"publish version 2", func(f *fixture) { _, _ = f.svc.PublishTemplate(ctx, checklist(1)) }, func(f *fixture) error { _, err := f.svc.PublishTemplate(ctx, checklist(2)); return err }},
		{"get a type", func(f *fixture) { f.withTruckType() }, func(f *fixture) error { _, err := f.svc.GetType(ctx, "reach-truck"); return err }},
		{"list types", func(f *fixture) { f.withTruckType() }, func(f *fixture) error { _, err := f.svc.ListTypes(ctx, usecases.ListTypesQuery{}); return err }},
		{"get a unit", withUnit, func(f *fixture) error { _, err := f.svc.GetUnit(ctx, site, "RT-01"); return err }},
		{"list units", withUnit, func(f *fixture) error {
			_, err := f.svc.ListUnits(ctx, usecases.ListUnitsQuery{Site: site})
			return err
		}},
		{"get a template", func(f *fixture) { f.withTruckType() }, func(f *fixture) error { _, err := f.svc.GetTemplate(ctx, "pre-use", 1); return err }},
		{"get the latest template", func(f *fixture) { f.withTruckType() }, func(f *fixture) error { _, err := f.svc.GetLatestTemplate(ctx, "pre-use"); return err }},
		{"get an inspection", func(f *fixture) { withUnit(f); _ = submit(f, answers) }, func(f *fixture) error {
			_, err := f.svc.GetInspection(ctx, memory.SeqInspectionID(1).String())
			return err
		}},
		{"list inspections", func(f *fixture) { withUnit(f); _ = submit(f, answers) }, func(f *fixture) error {
			_, err := f.svc.ListInspections(ctx, usecases.ListInspectionsQuery{Site: site, UnitCode: "RT-01"})
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) { failEveryStep(t, c.setup, c.action) })
	}
}

// failEveryStep runs the command with the Nth port call failing, for each N from 1 until the command completes with
// no call left to fail, and checks each time that the command answered the store's error and left nothing behind.
func failEveryStep(t *testing.T, setup func(*fixture), action func(*fixture) error) {
	t.Helper()
	for step := 1; ; step++ {
		f, inj := faulty(t)
		setup(f)
		f.events()
		inj.calls, inj.failAt = 0, step
		err := action(f)
		if inj.calls < step {
			if err != nil {
				t.Fatalf("the command made %d port calls and failed without a fault: %v", inj.calls, err)
			}
			if step == 1 {
				t.Fatal("the command made no port call")
			}
			return
		}
		if !errors.Is(err, errInjected) {
			t.Fatalf("a fault at port call %d answered %v, want the store's error", step, err)
		}
		if events := f.events(); len(events) != 0 {
			t.Fatalf("a fault at port call %d left events %v", step, events)
		}
		inj.failAt = 0
		if err := action(f); err != nil {
			t.Fatalf("after a fault at port call %d the command cannot run: %v (it left state behind)", step, err)
		}
	}
}
