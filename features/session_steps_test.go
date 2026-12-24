package features_test

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// newest returns the id and the view of the newest session of the associate at the site.
func (a *appWorld) newest(who, site string) (string, string, string, error) {
	page, err := a.svc.ListSessions(context.Background(), usecases.ListSessionsQuery{Site: site, AssociateID: who, Limit: 1})
	if err != nil || len(page.Items) == 0 {
		return "", "", "", fmt.Errorf("%s has no session at %s (%v)", who, site, err)
	}
	s := page.Items[0]
	return s.ID, s.Status, s.EndedReason, nil
}

func registerSessionSteps(sc *godog.ScenarioContext, a *appWorld) {
	registerSignOnSteps(sc, a)
	registerEndSteps(sc, a)
	registerPolicySteps(sc, a)
	registerLicenceSteps(sc, a)
}

func registerSignOnSteps(sc *godog.ScenarioContext, a *appWorld) {
	sc.Step(`^"([^"]*)" signs on to "([^"]*)" at "([^"]*)"$`, func(who, code, site string) error {
		a.signed, a.err = a.svc.SignOn(context.Background(), usecases.SignOnInput{Site: site, UnitCode: code, AssociateID: who})
		return nil
	})
	sc.Step(`^the sign-on made a new session$`, func() error {
		if a.err != nil || !a.signed.Created {
			return fmt.Errorf("the sign-on answered %v (created %v), want a new session", a.err, a.signed.Created)
		}
		return nil
	})
	sc.Step(`^the sign-on answered the session that exists already$`, func() error {
		if a.err != nil || a.signed.Created || a.signed.Session.ID == "" {
			return fmt.Errorf("the sign-on answered %v (created %v), want the session that exists", a.err, a.signed.Created)
		}
		return nil
	})
	sc.Step(`^the sign-on is refused as "([^"]*)"$`, a.refusal)
	sc.Step(`^the sign-on says the licence was (checked|not checked)$`, func(state string) error {
		for i := len(a.store.Appended()) - 1; i >= 0; i-- {
			if on, ok := a.store.Appended()[i].(session.SignedOn); ok {
				if on.LicenceChecked != (state == "checked") {
					return fmt.Errorf("the sign-on event says licence checked = %v", on.LicenceChecked)
				}
				return nil
			}
		}
		return fmt.Errorf("no sign-on event was raised")
	})
	sc.Step(`^the unit "([^"]*)" at "([^"]*)" is (taken out of service|put on its charger)$`, func(code, site, how string) error {
		var err error
		if how == "put on its charger" {
			_, err = a.svc.StartCharging(context.Background(), site, code)
		} else {
			_, err = a.svc.TakeUnitOutOfService(context.Background(), site, code, "REPAIR")
		}
		return err
	})
	sc.Step(`^a defect is reported on the unit "([^"]*)" at "([^"]*)"$`, func(code, site string) error {
		_, err := a.svc.ReportDefect(context.Background(), site, code)
		return err
	})
}

func registerEndSteps(sc *godog.ScenarioContext, a *appWorld) {
	sc.Step(`^the newest session of "([^"]*)" at "([^"]*)" is "(ACTIVE|ENDED)"$`, func(who, site, want string) error {
		_, status, _, err := a.newest(who, site)
		if err != nil || status != want {
			return fmt.Errorf("the newest session of %s is %q (%v), want %s", who, status, err, want)
		}
		return nil
	})
	sc.Step(`^the newest session of "([^"]*)" at "([^"]*)" ended for "([^"]*)"$`, func(who, site, want string) error {
		_, status, reason, err := a.newest(who, site)
		if err != nil || status != "ENDED" || reason != want {
			return fmt.Errorf("the newest session of %s is %s for %q (%v), want it ended for %s", who, status, reason, err, want)
		}
		return nil
	})
	sc.Step(`^the newest session of "([^"]*)" at "([^"]*)" is signed off$`, func(who, site string) error {
		id, _, _, err := a.newest(who, site)
		if err != nil {
			return err
		}
		_, err = a.svc.SignOff(context.Background(), id, "")
		return err
	})
	sc.Step(`^the supervisor ends the newest session of "([^"]*)" at "([^"]*)" for "([^"]*)"$`, func(who, site, reason string) error {
		id, _, _, err := a.newest(who, site)
		if err != nil {
			return err
		}
		_, err = a.svc.EndSession(context.Background(), id, reason)
		return err
	})
	sc.Step(`^(\d+) hours pass$`, func(hours int) error {
		a.clock.Advance(time.Duration(hours) * time.Hour)
		return nil
	})
	sc.Step(`^the sweep runs$`, func() error {
		a.sweep, a.err = a.svc.SweepSessions(context.Background(), 0)
		return a.err
	})
	sc.Step(`^the sweep ended (\d+) sessions?$`, func(want int) error {
		if a.sweep.Ended != want || a.sweep.Failed != 0 {
			return fmt.Errorf("the sweep ended %d and failed %d, want %d ended", a.sweep.Ended, a.sweep.Failed, want)
		}
		return nil
	})
}

func registerPolicySteps(sc *godog.ScenarioContext, a *appWorld) {
	sc.Step(`^the site "([^"]*)" checks licences$`, func(site string) error {
		a.changePolicy(site, func(in *usecases.ChangePolicyInput) { in.LicenceCheck = true })
		return a.err
	})
	sc.Step(`^the site "([^"]*)" is told to check licences$`, func(site string) error {
		a.changePolicy(site, func(in *usecases.ChangePolicyInput) { in.LicenceCheck = true })
		return nil
	})
	sc.Step(`^the site "([^"]*)" caps a session at (\d+) hours$`, func(site string, hours int) error {
		a.changePolicy(site, func(in *usecases.ChangePolicyInput) { in.SessionMaxHours = hours })
		return nil
	})
	sc.Step(`^the policy change is refused as "([^"]*)"$`, a.refusal)
	sc.Step(`^the policy of "([^"]*)" is the default$`, func(site string) error {
		p, err := a.svc.GetSitePolicy(context.Background(), site)
		if err != nil || p.Version != 0 || p.LicenceCheck || p.PreUseGate || p.InspectionValidityHours != 8 || p.SessionMaxHours != 12 {
			return fmt.Errorf("the policy of %s = %+v (%v), want the default", site, p, err)
		}
		return nil
	})
	sc.Step(`^the policy of "([^"]*)" checks licences at version (\d+)$`, func(site string, version int) error {
		p, err := a.svc.GetSitePolicy(context.Background(), site)
		if err != nil || !p.LicenceCheck || int(p.Version) != version {
			return fmt.Errorf("the policy of %s = %+v (%v), want licences checked at version %d", site, p, err, version)
		}
		return nil
	})
}

// nextVersion is the version the feed would give the next event of the key.
func (a *appWorld) nextVersion(who, q string) int64 {
	a.versions[who+"|"+q]++
	return a.versions[who+"|"+q]
}

func (a *appWorld) grant(who, q string, from, until time.Time) error {
	_, err := a.svc.ApplyLicenceGrant(context.Background(), usecases.GrantInput{AssociateID: who, Qualification: q, ValidFrom: from, ValidUntil: until, Version: a.nextVersion(who, q)})
	return err
}

func (a *appWorld) revoke(who, q string) error {
	_, err := a.svc.ApplyLicenceRevoke(context.Background(), usecases.RevokeInput{AssociateID: who, Qualification: q, At: a.clock.Now(), Version: a.nextVersion(who, q)})
	return err
}

func registerLicenceSteps(sc *godog.ScenarioContext, a *appWorld) {
	hour := time.Hour
	sc.Step(`^the licence feed has delivered$`, func() error { return a.grant("feed-probe", "probe", a.clock.Now().Add(-hour), time.Time{}) })
	sc.Step(`^nobody holds a licence "([^"]*)"$`, func(string) error { return nil })
	sc.Step(`^"([^"]*)" holds the licence "([^"]*)"$`, func(who, q string) error { return a.grant(who, q, a.clock.Now().Add(-hour), time.Time{}) })
	sc.Step(`^"([^"]*)" holds the licence "([^"]*)" that ended an hour ago$`, func(who, q string) error {
		return a.grant(who, q, a.clock.Now().Add(-3*hour), a.clock.Now().Add(-hour))
	})
	sc.Step(`^"([^"]*)" holds the licence "([^"]*)" that starts in an hour$`, func(who, q string) error {
		return a.grant(who, q, a.clock.Now().Add(hour), time.Time{})
	})
	sc.Step(`^"([^"]*)" holds the licence "([^"]*)" that was revoked$`, func(who, q string) error {
		if err := a.grant(who, q, a.clock.Now().Add(-hour), time.Time{}); err != nil {
			return err
		}
		return a.revoke(who, q)
	})
	sc.Step(`^the licence "([^"]*)" of "([^"]*)" is revoked$`, func(q, who string) error { return a.revoke(who, q) })
	sc.Step(`^"([^"]*)" is granted the licence "([^"]*)" again with an end an hour ago$`, func(who, q string) error {
		return a.grant(who, q, a.clock.Now().Add(-3*hour), a.clock.Now().Add(-hour))
	})
	sc.Step(`^the events (\d) (\d) (\d) are applied for the licence "([^"]*)" of "([^"]*)"$`, func(e1, e2, e3 int, q, who string) error {
		a.outcomes = nil
		for _, e := range []int{e1, e2, e3} {
			out, err := a.applyNumbered(e, q, who)
			if err != nil {
				return err
			}
			a.outcomes = append(a.outcomes, out)
		}
		return nil
	})
	sc.Step(`^the outcomes are "([^"]*)"$`, func(want string) error {
		if got := strings.Join(a.outcomes, " "); got != want {
			return fmt.Errorf("the outcomes are %q, want %q", got, want)
		}
		return nil
	})
}

// applyNumbered applies event n of the feed's story: 1 grants at version 1, 2 revokes at version 2 and 3 grants again
// at version 3, with an end a day away; the versions are the feed's, whatever the order they are applied in.
func (a *appWorld) applyNumbered(n int, q, who string) (string, error) {
	ctx := context.Background()
	now := a.clock.Now()
	switch n {
	case 2:
		got, err := a.svc.ApplyLicenceRevoke(ctx, usecases.RevokeInput{AssociateID: who, Qualification: q, At: now, Version: 2})
		return got.Outcome, err
	case 3:
		got, err := a.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: who, Qualification: q, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(24 * time.Hour), Version: 3})
		return got.Outcome, err
	}
	got, err := a.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: who, Qualification: q, ValidFrom: now.Add(-time.Hour), Version: 1})
	return got.Outcome, err
}
