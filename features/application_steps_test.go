package features_test

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// appWorld drives the real use cases over the in-memory twin.
type appWorld struct {
	svc      *usecases.Service
	store    *memory.Store
	clock    *memory.FixedClock
	seen     int
	err      error
	result   string
	repeat   bool
	signed   views.SignedOnView
	sweep    views.SweepView
	outcomes []string
	versions map[string]int64 // the licence feed's version per associate and qualification
}

func newAppWorld() *appWorld {
	s, clock := memory.NewStore(), memory.NewFixedClock(clockStart)
	svc := usecases.NewService(usecases.Deps{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), UoW: s, Clock: clock, Ids: memory.NewSeqIds(), Events: s,
	})
	return &appWorld{svc: svc, store: s, clock: clock, versions: map[string]int64{}}
}

var clockStart = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

var checklistItems = []usecases.ItemInput{
	{Code: "horn", Text: "The horn sounds", Required: true},
	{Code: "brakes", Text: "The brakes hold", Required: true, AllowNotApplicable: true},
	{Code: "mirror", Text: "The mirror is clean", AllowNotApplicable: true},
}

func (a *appWorld) refusal(want string) error {
	p, ok := usecases.Describe(a.err)
	if a.err == nil || !ok || p.Slug != want {
		return fmt.Errorf("the answer was %v (a problem %q), want a refusal as %q", a.err, p.Slug, want)
	}
	return nil
}

func (a *appWorld) unit(site, code string) (views.UnitView, error) {
	return a.svc.GetUnit(context.Background(), site, code)
}

// changePolicy changes the policy of the site through the use case, keeping the settings edit leaves alone, and keeps
// the answer.
func (a *appWorld) changePolicy(site string, edit func(*usecases.ChangePolicyInput)) {
	ctx := context.Background()
	cur, err := a.svc.GetSitePolicy(ctx, site)
	if err != nil {
		a.err = err
		return
	}
	in := usecases.ChangePolicyInput{
		Site: site, LicenceCheck: cur.LicenceCheck, PreUseGate: cur.PreUseGate, InspectionValidityHours: cur.InspectionValidityHours,
		SessionMaxHours: cur.SessionMaxHours, ExpectedVersion: cur.Version,
	}
	edit(&in)
	_, a.err = a.svc.ChangeSitePolicy(ctx, in)
}

func (a *appWorld) setGate(site string, on bool) error {
	a.changePolicy(site, func(in *usecases.ChangePolicyInput) { in.PreUseGate = on })
	return a.err
}

func answersOf(spec string) map[string]string {
	out := map[string]string{}
	for _, pair := range strings.Fields(spec) {
		k, v, _ := strings.Cut(pair, "=")
		out[k] = v
	}
	return out
}

func registerAppSteps(sc *godog.ScenarioContext, a *appWorld) {
	ctx := context.Background()
	sc.Step(`^the checklist "([^"]*)" version (\d+) is published$`, func(id string, v int) error {
		_, err := a.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: id, Version: v, Title: "Pre-use check", Items: checklistItems})
		return err
	})
	sc.Step(`^a powered truck type "([^"]*)" pinning the checklist "([^"]*)" version (\d+) is defined$`, func(code, id string, v int) error {
		_, err := a.svc.DefineType(ctx, usecases.TypeInput{
			Code: code, Name: "Reach truck", Class: "POWERED_TRUCK", LicenceQualification: "reach-truck", RequiresPreUseCheck: true,
			ChecklistTemplateID: id, ChecklistTemplateVersion: v,
		})
		a.seen = len(a.store.EventNames()) // the definition is the scenario's setting, not what it observes
		return err
	})
	sc.Step(`^the site "([^"]*)" has its pre-use gate (on|off)$`, func(site, state string) error { return a.setGate(site, state == "on") })
	sc.Step(`^the unit "([^"]*)" is registered at "([^"]*)"$`, func(code, site string) error {
		_, err := a.svc.RegisterUnit(ctx, site, code, "reach-truck")
		return err
	})
	registerAppCommands(sc, a)
	registerAppOutcomes(sc, a)
	registerSessionSteps(sc, a)
}

func registerAppCommands(sc *godog.ScenarioContext, a *appWorld) {
	ctx := context.Background()
	sc.Step(`^"([^"]*)" submits an inspection of "([^"]*)" at "([^"]*)" on checklist version (\d+) with "([^"]*)"$`, func(who, code, site string, v int, spec string) error {
		got, err := a.svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{Site: site, UnitCode: code, AssociateID: who, TemplateVersion: v, Answers: answersOf(spec)})
		a.err, a.result = err, got.Inspection.Result
		return nil
	})
	sc.Step(`^the unit "([^"]*)" at "([^"]*)" is taken out of service for "([^"]*)"$`, func(code, site, reason string) error {
		_, err := a.svc.TakeUnitOutOfService(ctx, site, code, reason)
		return err
	})
	sc.Step(`^the unit "([^"]*)" at "([^"]*)" is returned to service$`, func(code, site string) error {
		_, err := a.svc.ReturnUnitToService(ctx, site, code)
		return err
	})
	sc.Step(`^the checklist "([^"]*)" version (\d+) is published again with the same items$`, func(id string, v int) error {
		got, err := a.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: id, Version: v, Title: "Pre-use check", Items: checklistItems})
		a.err, a.repeat = err, err == nil && !got.Created
		return nil
	})
	sc.Step(`^the checklist "([^"]*)" version (\d+) is published again with the item "([^"]*)" required$`, func(id string, v int, item string) error {
		items := append([]usecases.ItemInput(nil), checklistItems...)
		for i := range items {
			items[i].Required = items[i].Required || items[i].Code == item
		}
		_, a.err = a.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: id, Version: v, Title: "Pre-use check", Items: items})
		return nil
	})
	sc.Step(`^the type "([^"]*)" is redefined as a mobile aid$`, func(code string) error {
		_, a.err = a.svc.RedefineType(ctx, usecases.TypeInput{Code: code, Name: "Reach truck", Class: "MOBILE_AID"}, 1)
		return nil
	})
	sc.Step(`^the use cases' events so far are forgotten$`, func() error {
		a.seen = len(a.store.EventNames())
		return nil
	})
}

func registerAppOutcomes(sc *godog.ScenarioContext, a *appWorld) {
	sc.Step(`^the recorded result is "([^"]*)"$`, func(want string) error {
		if a.err != nil || a.result != want {
			return fmt.Errorf("the inspection answered %v with result %q, want %q", a.err, a.result, want)
		}
		return nil
	})
	sc.Step(`^the use case refuses the inspection as "([^"]*)"$`, a.refusal)
	sc.Step(`^the use case refuses the type as "([^"]*)"$`, a.refusal)
	sc.Step(`^the use case refuses the publication as "([^"]*)"$`, a.refusal)
	sc.Step(`^the use case answers a repeat$`, func() error {
		if a.err != nil || !a.repeat {
			return fmt.Errorf("the publication answered %v, repeat %v", a.err, a.repeat)
		}
		return nil
	})
	sc.Step(`^the service says the unit "([^"]*)" at "([^"]*)" is "([^"]*)" at version (\d+)$`, func(code, site, status string, version int) error {
		u, err := a.unit(site, code)
		if err != nil || u.Status != status || int(u.Version) != version {
			return fmt.Errorf("the unit is %+v (%v), want %s at version %d", u, err, status, version)
		}
		return nil
	})
	sc.Step(`^the unit "([^"]*)" at "([^"]*)" holds a pass$`, func(code, site string) error { return a.expectPass(code, site, true) })
	sc.Step(`^the unit "([^"]*)" at "([^"]*)" holds no pass$`, func(code, site string) error { return a.expectPass(code, site, false) })
	sc.Step(`^the events are "([^"]*)"$`, func(want string) error {
		all := a.store.EventNames()
		if got := strings.Join(all[a.seen:], ", "); got != want {
			return fmt.Errorf("the events are %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^the use cases raised no event$`, func() error {
		if all := a.store.EventNames(); len(all) != a.seen {
			return fmt.Errorf("events were raised: %v", all[a.seen:])
		}
		return nil
	})
}

func (a *appWorld) expectPass(code, site string, want bool) error {
	u, err := a.unit(site, code)
	if err != nil {
		return err
	}
	if has := u.LastPassAt != nil; has != want {
		return fmt.Errorf("the unit holds a pass = %v, want %v (%+v)", has, want, u)
	}
	return nil
}
