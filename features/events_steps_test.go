package features_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/application/ports"
)

// The steps that look at what the commands published. A backend says what it published so far, in order (the twin:
// every event the use cases appended, encoded as the outbox writer encodes it; Postgres: the rows of outbox_events the
// real writer wrote), and a scenario compares what was published since the last look with a table.

// publishedEvent is one published message: its full type, its Kafka key and its data.
type publishedEvent struct {
	Type string
	Key  string
	Data map[string]any
}

// name is the event's short name: the last segment of its type.
func (e publishedEvent) name() string { return e.Type[strings.LastIndex(e.Type, ".")+1:] }

// publishedOf reads the data of a stored or encoded message.
func publishedOf(typ, key string, value []byte) (publishedEvent, error) {
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(value, &env); err != nil {
		return publishedEvent{}, fmt.Errorf("a published message is not JSON: %w", err)
	}
	return publishedEvent{Type: typ, Key: key, Data: env.Data}, nil
}

// encodedEvents encodes the domain events the use cases appended, the way the outbox writer does.
func encodedEvents(appended []ports.Event) ([]publishedEvent, error) {
	var out []publishedEvent
	for _, ev := range appended {
		m, err := events.Encoder{}.Encode(context.Background(), ev)
		if err != nil {
			return nil, err
		}
		p, err := publishedOf(m.EventType, string(m.Key), m.Value)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// look is every event published since the last look; the cursor moves to the end.
func (r *restWorld) look() ([]publishedEvent, error) {
	r.ensure()
	all, err := r.app.published()
	if err != nil {
		return nil, err
	}
	fresh := all[min(r.looked, len(all)):]
	r.looked = len(all)
	r.lastLook = fresh
	return fresh, nil
}

// status is the status a unit event says the unit is in after the command.
func (e publishedEvent) status() string {
	for _, k := range []string{"unit_status", "status"} {
		if s, ok := e.Data[k].(string); ok {
			return s
		}
	}
	return "-"
}

func (e publishedEvent) text(k string) string {
	if s, ok := e.Data[k].(string); ok {
		return s
	}
	return "-"
}

func registerRestEventSteps(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^I look at what has been published$`, func() error {
		_, err := r.look()
		return err
	})
	sc.Step(`^these events were published since the last look:$`, func(table *godog.Table) error {
		got, err := r.look()
		if err != nil {
			return err
		}
		rows := table.Rows[1:]
		if len(got) != len(rows) {
			return fmt.Errorf("%d events were published, the scenario lists %d: %s", len(got), len(rows), describe(got))
		}
		for i, row := range rows {
			c := row.Cells
			want := [4]string{c[0].Value, c[1].Value, c[2].Value, c[3].Value}
			have := [4]string{got[i].name(), got[i].text("unit_code"), got[i].status(), got[i].text("reason_code")}
			if want != have {
				return fmt.Errorf("event %d is %v, the scenario says %v: %s", i+1, have, want, describe(got))
			}
		}
		return nil
	})
	sc.Step(`^nothing was published since the last look$`, func() error {
		got, err := r.look()
		if err != nil {
			return err
		}
		if len(got) != 0 {
			return fmt.Errorf("published since the last look: %s", describe(got))
		}
		return nil
	})
	sc.Step(`^the published events of the unit carry its id as the key and one version, the version of the unit "([^"]*)" at "([^"]*)"$`, func(unit, site string) error {
		return r.sameUnitVersion(unit, site)
	})
	sc.Step(`^the session of "([^"]*)" at "([^"]*)" is ended by "([^"]*)"$`, func(unit, site, how string) error {
		return r.endSession(unit, site, how)
	})
	sc.Step(`^the published events carry the type code as the key$`, func() error {
		for _, e := range r.lastLook {
			if e.Key != e.Data["type_code"] {
				return fmt.Errorf("%s is keyed by %q, want the type code %v", e.name(), e.Key, e.Data["type_code"])
			}
		}
		return nil
	})
}

// sameUnitVersion checks the events of the last look: each is keyed by the unit's id, all carry one version, and it is
// the version the unit has now.
func (r *restWorld) sameUnitVersion(unit, site string) error {
	last := r.last
	defer func() { r.last = last }()
	a := r.send(http.MethodGet, "/sites/"+site+"/equipment-units/"+unit, "", "", false)
	if err := r.mustAnswer("read "+unit, a, http.StatusOK); err != nil {
		return err
	}
	id, version := fmt.Sprint(member(r.object(), "unit_id")), member(r.object(), "version")
	if len(r.lastLook) == 0 {
		return fmt.Errorf("the last look found no event")
	}
	for _, e := range r.lastLook {
		if e.Key != id || e.Data["unit_id"] != id || e.Data["version"] != version {
			return fmt.Errorf("%s: key %q, unit_id %v, version %v; the unit is %s at version %v", e.name(), e.Key, e.Data["unit_id"], e.Data["version"], id, version)
		}
	}
	return nil
}

func describe(evs []publishedEvent) string {
	var parts []string
	for _, e := range evs {
		parts = append(parts, fmt.Sprintf("%s(%s,%s,%s)", e.name(), e.text("unit_code"), e.status(), e.text("reason_code")))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// endSession ends the active session of the unit in one of the ways a session ends over HTTP, and the clock.
func (r *restWorld) endSession(unit, site, how string) error {
	base := "/sites/" + site + "/equipment-units/" + unit
	var a reply
	switch how {
	case "an operator sign-off", "a supervisor sign-off":
		reason := map[string]string{"an operator sign-off": "OPERATOR", "a supervisor sign-off": "SUPERVISOR"}[how]
		id, err := r.activeSession(unit, site)
		if err != nil {
			return err
		}
		a = r.send(http.MethodPost, "/equipment-sessions/"+id+"/sign-offs", r.fresh(), fmt.Sprintf(`{"reason_code":%q}`, reason), true)
	case "the sweep past the cap":
		r.ensure()
		r.app.advance(13 * time.Hour)
		out, err := r.app.sweep(context.Background())
		if err != nil || out.Ended != 1 {
			return fmt.Errorf("the sweep ended %d sessions (error %v), want 1", out.Ended, err)
		}
		return nil
	case "a defect report":
		a = r.send(http.MethodPost, base+"/defect-reports", r.fresh(), "", false)
	case "taking the unit out of service":
		a = r.send(http.MethodPost, base+"/out-of-service-periods", r.fresh(), `{"reason":"REPAIR"}`, true)
	default:
		return fmt.Errorf("the scenario names an unknown way to end a session: %q", how)
	}
	return r.mustAnswer(how, a, http.StatusOK)
}

// activeSession is the id of the active session of the unit, read through the listing the floor client uses.
func (r *restWorld) activeSession(unit, site string) (string, error) {
	last := r.last
	defer func() { r.last = last }()
	a := r.send(http.MethodGet, "/sites/"+site+"/equipment-sessions?status=ACTIVE&unit_code="+unit, "", "", false)
	if err := r.mustAnswer("list the sessions of "+unit, a, http.StatusOK); err != nil {
		return "", err
	}
	items, _ := r.object()["items"].([]any)
	if len(items) != 1 {
		return "", fmt.Errorf("%s has %d active sessions, want 1: %s", unit, len(items), a.body)
	}
	return fmt.Sprint(items[0].(map[string]any)["session_id"]), nil
}
