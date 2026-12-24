package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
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

func (r faultyUnits) Get(ctx context.Context, id shared.UnitID) (*equipment.Unit, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.UnitRepo.Get(ctx, id)
}

func (r faultyUnits) GetForUpdate(ctx context.Context, id shared.UnitID) (*equipment.Unit, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.UnitRepo.GetForUpdate(ctx, id)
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

func (r faultyPolicies) Save(ctx context.Context, p *policy.Policy, v int64) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.PolicyRepo.Save(ctx, p, v)
}

type faultySessions struct {
	ports.SessionRepo
	inj *injector
}

func (r faultySessions) Save(ctx context.Context, s *session.Session, v int64) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.SessionRepo.Save(ctx, s, v)
}

func (r faultySessions) Get(ctx context.Context, id shared.SessionID) (*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.Get(ctx, id)
}

func (r faultySessions) GetForUpdate(ctx context.Context, id shared.SessionID) (*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.GetForUpdate(ctx, id)
}

func (r faultySessions) ActiveByUnit(ctx context.Context, u shared.UnitID) (*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.ActiveByUnit(ctx, u)
}

func (r faultySessions) ActiveByUnitForUpdate(ctx context.Context, u shared.UnitID) (*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.ActiveByUnitForUpdate(ctx, u)
}

func (r faultySessions) ActiveByAssociate(ctx context.Context, a shared.AssociateID) (*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.ActiveByAssociate(ctx, a)
}

func (r faultySessions) List(ctx context.Context, f repository.SessionFilter) ([]*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.List(ctx, f)
}

func (r faultySessions) ListActive(ctx context.Context, f repository.ActiveFilter) ([]*session.Session, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.ListActive(ctx, f)
}

func (r faultySessions) ActiveSites(ctx context.Context) ([]shared.SiteCode, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.SessionRepo.ActiveSites(ctx)
}

type faultyLicences struct {
	ports.LicenceRepo
	inj *injector
}

func (r faultyLicences) Save(ctx context.Context, st *licence.Standing, v int64) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.LicenceRepo.Save(ctx, st, v)
}

func (r faultyLicences) Get(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.LicenceRepo.Get(ctx, a, q)
}

func (r faultyLicences) GetForShare(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.LicenceRepo.GetForShare(ctx, a, q)
}

func (r faultyLicences) GetForUpdate(ctx context.Context, a shared.AssociateID, q shared.QualificationName) (*licence.Standing, error) {
	if err := r.inj.hit(); err != nil {
		return nil, err
	}
	return r.LicenceRepo.GetForUpdate(ctx, a, q)
}

type faultyFeed struct {
	ports.LicenceFeed
	inj *injector
}

func (r faultyFeed) LastAppliedAt(ctx context.Context) (time.Time, bool, error) {
	if err := r.inj.hit(); err != nil {
		return time.Time{}, false, err
	}
	return r.LicenceFeed.LastAppliedAt(ctx)
}

func (r faultyFeed) RecordApplied(ctx context.Context, at time.Time) error {
	if err := r.inj.hit(); err != nil {
		return err
	}
	return r.LicenceFeed.RecordApplied(ctx, at)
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
		Inspections: faultyInspections{s.Inspections(), inj}, Policies: faultyPolicies{s.Policies(), inj}, Sessions: faultySessions{s.Sessions(), inj},
		Licences: faultyLicences{s.Licences(), inj}, Feed: faultyFeed{s.Feed(), inj}, UoW: s, Clock: clock, Ids: ids,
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

// The same for the sessions, the policy, the licence copy and the sweep: every port call of every command fails in
// turn, and the command is whole or not at all.
func TestAFailingStoreFailsASessionCommandWholeAtEveryStep(t *testing.T) {
	ctx := context.Background()
	withUnit := func(f *fixture) { f.withTruckType(); f.register("RT-01", "reach-truck") }
	signedOn := func(f *fixture) { withUnit(f); f.signOn("RT-01") }
	licensed := func(f *fixture) {
		withUnit(f)
		f.licenceFeedLive()
		_, _ = f.sitePolicy(true, false, 8, 12)
		f.grant("op-RT-01", "reach-truck", 1, time.Time{})
		f.signOn("RT-01")
	}
	sessionID := memory.SeqSessionID(1).String()
	for _, c := range []struct {
		name   string
		setup  func(f *fixture)
		action func(f *fixture) error
	}{
		{"sign on", withUnit, func(f *fixture) error { _, err := f.signOnAs("RT-01", "A-1"); return err }},
		{"sign on with the licence check", func(f *fixture) {
			withUnit(f)
			f.licenceFeedLive()
			_, _ = f.sitePolicy(true, false, 8, 12)
			f.grant("A-1", "reach-truck", 1, time.Time{})
		}, func(f *fixture) error { _, err := f.signOnAs("RT-01", "A-1"); return err }},
		{"sign on again", signedOn, func(f *fixture) error { _, err := f.signOnAs("RT-01", "op-RT-01"); return err }},
		{"sign off", signedOn, func(f *fixture) error { _, err := f.svc.SignOff(ctx, sessionID, ""); return err }},
		{"sign off again", func(f *fixture) { signedOn(f); _, _ = f.svc.SignOff(ctx, sessionID, "") }, func(f *fixture) error { _, err := f.svc.SignOff(ctx, sessionID, ""); return err }},
		{"end a session", signedOn, func(f *fixture) error { _, err := f.svc.EndSession(ctx, sessionID, "LICENCE_EXPIRED"); return err }},
		{"take a unit in use out of service", signedOn, func(f *fixture) error {
			_, err := f.svc.TakeUnitOutOfService(ctx, site, "RT-01", "REPAIR")
			return err
		}},
		{"report a defect", signedOn, func(f *fixture) error { _, err := f.svc.ReportDefect(ctx, site, "RT-01"); return err }},
		{"get a session", signedOn, func(f *fixture) error { _, err := f.svc.GetSession(ctx, sessionID); return err }},
		{"list sessions", signedOn, func(f *fixture) error {
			_, err := f.svc.ListSessions(ctx, usecases.ListSessionsQuery{Site: site, UnitCode: "RT-01", AssociateID: "op-RT-01", Status: "ACTIVE"})
			return err
		}},
		{"get the active session of a unit", signedOn, func(f *fixture) error { _, err := f.svc.GetActiveSessionForUnit(ctx, site, "RT-01"); return err }},
		{"get the policy", func(f *fixture) {}, func(f *fixture) error { _, err := f.svc.GetSitePolicy(ctx, site); return err }},
		{"change the policy", func(f *fixture) { f.licenceFeedLive() }, func(f *fixture) error {
			_, err := f.svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: site, LicenceCheck: true, InspectionValidityHours: 8, SessionMaxHours: 12})
			return err
		}},
		{"change the policy to what it is", func(f *fixture) {}, func(f *fixture) error {
			_, err := f.svc.ChangeSitePolicy(ctx, usecases.ChangePolicyInput{Site: site, InspectionValidityHours: 8, SessionMaxHours: 12})
			return err
		}},
		{"apply a grant", func(f *fixture) {}, func(f *fixture) error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 1, t0, time.Time{}))
			return err
		}},
		{"apply a stale grant", func(f *fixture) { f.grant("A-1", "reach-truck", 3, time.Time{}) }, func(f *fixture) error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("A-1", "reach-truck", 2, t0, time.Time{}))
			return err
		}},
		{"apply a revoke that ends a session", licensed, func(f *fixture) error {
			_, err := f.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: "op-RT-01", Qualification: "reach-truck", At: t0, Version: 2})
			return err
		}},
		{"apply a grant that ends a session", licensed, func(f *fixture) error {
			_, err := f.svc.ApplyLicenceGrant(ctx, grantIn("op-RT-01", "reach-truck", 2, t0.Add(-2*time.Hour), t0.Add(-time.Hour)))
			return err
		}},
		{"sweep sessions", func(f *fixture) { signedOn(f); f.clock.Advance(13 * time.Hour) }, func(f *fixture) error {
			_, err := f.svc.SweepSessions(ctx, 0)
			return err
		}},
		{"sweep with nothing due", signedOn, func(f *fixture) error { _, err := f.svc.SweepSessions(ctx, 0); return err }},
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
