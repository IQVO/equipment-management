package features_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cucumber/godog"
)

// The setup the scenarios of the checklists, inspections, sessions and policy share, the values a scenario remembers
// from an answer, the clock and the sweep.

const (
	standardChecklist = `{"title":"Pre-use check","items":[` +
		`{"item_code":"horn","text":"The horn sounds","required":true},` +
		`{"item_code":"brakes","text":"The brakes hold","required":true,"allow_not_applicable":true},` +
		`{"item_code":"mirror","text":"The mirror is clean","allow_not_applicable":true}]}`

	reachTruckDefinition = `{"code":"reach-truck","name":"Reach truck","class":"POWERED_TRUCK","capabilities":["access:lift-high","hu:pallet"],` +
		`"limits":{"max_load_kg":2500,"max_lift_height_m":9.5,"positions":1},"licence_qualification":"reach-truck","requires_pre_use_check":true,` +
		`"checklist_template_id":"pre-use","checklist_template_version":1}`

	passingAnswers = `{"associate_id":"A-1","template_version":1,"answers":{"horn":"OK","brakes":"OK","mirror":"OK"}}`
)

func registerRestScenarioSteps(sc *godog.ScenarioContext, r *restWorld) {
	registerRestSetupB(sc, r)
	registerRestRemember(sc, r)
	registerRestTime(sc, r)
}

// mustAnswer fails unless the last answer has the status.
func (r *restWorld) mustAnswer(what string, a reply, status int) error {
	if a.status != status {
		return fmt.Errorf("%s = %d %s, want %d", what, a.status, a.body, status)
	}
	return nil
}

func registerRestSetupB(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^the checklist "([^"]*)" is published over HTTP$`, func(id string) error {
		a := r.send("PUT", "/equipment-checklist-templates/"+id+"/versions/1", r.fresh(), standardChecklist, true)
		return r.mustAnswer("publish "+id, a, http.StatusCreated)
	})
	sc.Step(`^the reach truck type is defined over HTTP$`, func() error {
		return r.mustAnswer("define the reach truck", r.send("POST", "/equipment-types", r.fresh(), reachTruckDefinition, true), http.StatusCreated)
	})
	sc.Step(`^the site "([^"]*)" sets its policy over HTTP: gate (on|off), validity (\d+) hours, cap (\d+) hours$`, func(site, gate string, validity, cap int) error {
		path := "/sites/" + site + "/equipment-policy"
		read := r.send("GET", path, "", "", false)
		if err := r.mustAnswer("read the policy of "+site, read, http.StatusOK); err != nil {
			return err
		}
		version := int(member(r.object(), "version").(float64))
		body := fmt.Sprintf(`{"licence_check":false,"pre_use_gate":%t,"inspection_validity_hours":%d,"session_max_hours":%d,"version":%d}`, gate == "on", validity, cap, version)
		return r.mustAnswer("set the policy of "+site, r.send("PUT", path, r.fresh(), body, true), http.StatusOK)
	})
	sc.Step(`^the unit "([^"]*)" at "([^"]*)" passes its inspection over HTTP$`, func(unit, site string) error {
		a := r.send("POST", "/sites/"+site+"/equipment-units/"+unit+"/inspections", r.fresh(), passingAnswers, true)
		if err := r.mustAnswer("inspect "+unit, a, http.StatusCreated); err != nil {
			return err
		}
		if got := fmt.Sprint(member(r.object(), "result")); got != "PASS" {
			return fmt.Errorf("the inspection of %s = %s, want PASS", unit, got)
		}
		return nil
	})
	sc.Step(`^"([^"]*)" is signed on to "([^"]*)" at "([^"]*)" over HTTP$`, func(associate, unit, site string) error {
		a := r.send("POST", "/sites/"+site+"/equipment-units/"+unit+"/sessions", r.fresh(), fmt.Sprintf(`{"associate_id":%q}`, associate), true)
		if err := r.mustAnswer("sign "+associate+" on", a, http.StatusCreated); err != nil {
			return err
		}
		r.vars["session-"+associate] = fmt.Sprint(member(r.object(), "session_id"))
		return nil
	})
}

func registerRestRemember(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^I remember the body member "([^"]*)" as "([^"]*)"$`, func(path, name string) error {
		v := member(r.object(), path)
		if v == nil {
			return fmt.Errorf("the answer has no %s: %s", path, r.last.body)
		}
		r.vars[name] = fmt.Sprint(v)
		return nil
	})
	sc.Step(`^the body has the member "([^"]*)"$`, func(path string) error {
		if member(r.object(), path) == nil {
			return fmt.Errorf("the answer has no %s: %s", path, r.last.body)
		}
		return nil
	})
	sc.Step(`^the body has no member "([^"]*)"$`, func(path string) error {
		if v := member(r.object(), path); v != nil {
			return fmt.Errorf("the answer has %s = %v: %s", path, v, r.last.body)
		}
		return nil
	})
	sc.Step(`^I POST to "([^"]*)" with no body under key "([^"]*)"$`, func(path, key string) error {
		r.request("POST", path, key, "", false)
		return nil
	})
}

func registerRestTime(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^the clock moves on by (\d+) (hours?|minutes?)$`, func(n int, unit string) error {
		r.ensure()
		d := time.Duration(n) * time.Minute
		if strings.HasPrefix(unit, "hour") {
			d = time.Duration(n) * time.Hour
		}
		r.app.advance(d)
		return nil
	})
	sc.Step(`^the session sweep runs$`, func() error {
		r.ensure()
		out, err := r.app.sweep(context.Background())
		if err != nil {
			return fmt.Errorf("the sweep failed: %w", err)
		}
		r.swept = out
		return nil
	})
	sc.Step(`^the pass of the sweep ended (\d+) sessions?$`, func(want int) error {
		if r.swept.Ended != want || r.swept.Failed != 0 {
			return fmt.Errorf("the sweep ended %d and failed %d, want %d and 0", r.swept.Ended, r.swept.Failed, want)
		}
		return nil
	})
}
