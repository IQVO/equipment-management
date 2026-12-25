package features_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/housekeeping"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// restApp is what a REST scenario talks to: the router, a way to move the clock the use cases and the idempotency
// store read, and the sweep pass the loop of cmd/api runs on its timer (the same housekeeping.SessionSweeper).
type restApp struct {
	handler http.Handler
	advance func(time.Duration)
	sweep   func(context.Context) (views.SweepView, error)
	// published is every event the commands published so far, in order.
	published func() ([]publishedEvent, error)
}

// restBackend builds the app a REST scenario talks to. The default is the real router over the in-memory twin; the
// integration build swaps in the same router over a real Postgres (rest_postgres_integration_test.go).
var restBackend = func(*testing.T) restApp { return twinApp() }

// currentT is the test the running suite belongs to; the Postgres backend needs it to make a database per scenario.
var currentT *testing.T

func twinApp() restApp {
	s, clock := memory.NewStore(), memory.NewFixedClock(clockStart)
	svc := usecases.NewService(usecases.Deps{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), UoW: s, Clock: clock, Ids: memory.NewSeqIds(), Events: s,
	})
	return restApp{
		handler: inboundhttp.NewRouter(&inboundhttp.Server{Service: svc, Idempotency: s.Idempotency(), UoW: s, Now: clock.Now}),
		advance: clock.Advance,
		sweep:   housekeeping.NewSessionSweeper(svc, nil).Pass,
		// The twin keeps the domain events the use cases appended; they are published as the outbox writer encodes them.
		published: func() ([]publishedEvent, error) { return encodedEvents(s.Appended()) },
	}
}

// reply is one HTTP answer.
type reply struct {
	status int
	header http.Header
	body   []byte
}

// restWorld is the per-scenario state of the REST scenarios.
type restWorld struct {
	app     restApp
	handler http.Handler
	last    reply
	prev    reply
	keys    int
	// vars are the values a scenario remembered from an answer; {name} in a later path or body is replaced by them.
	vars map[string]string
	// looked is how many published events the last look had seen, and lastLook the ones it found.
	looked   int
	lastLook []publishedEvent
	// swept is what the last pass of the session sweep did.
	swept views.SweepView
	// again is the last request a When step made, so "the same request again" and "the next page" can build on it.
	again struct {
		method, path, body string
		withBody           bool
	}
}

func newRestWorld() *restWorld { return &restWorld{vars: map[string]string{}} }

// subst replaces every remembered {name} in s by its value.
func (r *restWorld) subst(s string) string {
	for name, value := range r.vars {
		s = strings.ReplaceAll(s, "{"+name+"}", value)
	}
	return s
}

// ensure makes the handler on first use, so a scenario without REST steps does not boot a backend.
func (r *restWorld) ensure() {
	if r.handler == nil {
		r.app = restBackend(currentT)
		r.handler = r.app.handler
	}
}

func (r *restWorld) send(method, path, key, body string, withBody bool) reply {
	r.ensure()
	path, body = r.subst(path), r.subst(body)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if withBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	r.handler.ServeHTTP(rec, req)
	r.prev, r.last = r.last, reply{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
	return r.last
}

// request is send for a When step: it also remembers the request.
func (r *restWorld) request(method, path, key, body string, withBody bool) reply {
	r.again.method, r.again.path, r.again.body, r.again.withBody = method, path, body, withBody
	return r.send(method, path, key, body, withBody)
}

func (r *restWorld) fresh() string {
	r.keys++
	return fmt.Sprintf("scenario-key-%d", r.keys)
}

func registerRestSteps(sc *godog.ScenarioContext, r *restWorld) {
	registerRestWhen(sc, r)
	registerRestSetup(sc, r)
	registerRestThen(sc, r)
	registerRestLists(sc, r)
	registerRestScenarioSteps(sc, r)
	registerRestEventSteps(sc, r)
}

func registerRestSetup(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^the type "([^"]*)" of class "([^"]*)" is defined over HTTP$`, func(code, class string) error {
		body := fmt.Sprintf(`{"code":%q,"name":%q,"class":%q}`, code, code, class)
		if a := r.send("POST", "/equipment-types", r.fresh(), body, true); a.status != http.StatusCreated {
			return fmt.Errorf("define %s = %d %s", code, a.status, a.body)
		}
		return nil
	})
	sc.Step(`^the unit "([^"]*)" of type "([^"]*)" is registered at "([^"]*)" over HTTP$`, func(unit, typ, site string) error {
		body := fmt.Sprintf(`{"unit_code":%q,"type_code":%q}`, unit, typ)
		if a := r.send("POST", "/sites/"+site+"/equipment-units", r.fresh(), body, true); a.status != http.StatusCreated {
			return fmt.Errorf("register %s = %d %s", unit, a.status, a.body)
		}
		return nil
	})
}

func registerRestWhen(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^I POST to "([^"]*)" under a fresh key:$`, func(path string, doc *godog.DocString) error {
		r.request("POST", path, r.fresh(), doc.Content, true)
		return nil
	})
	sc.Step(`^I PUT "([^"]*)" under a fresh key:$`, func(path string, doc *godog.DocString) error {
		r.request("PUT", path, r.fresh(), doc.Content, true)
		return nil
	})
	sc.Step(`^I POST to "([^"]*)" under key "([^"]*)":$`, func(path, key string, doc *godog.DocString) error {
		r.request("POST", path, key, doc.Content, true)
		return nil
	})
	sc.Step(`^I PUT "([^"]*)" under key "([^"]*)":$`, func(path, key string, doc *godog.DocString) error {
		r.request("PUT", path, key, doc.Content, true)
		return nil
	})
	sc.Step(`^I POST to "([^"]*)" without a key:$`, func(path string, doc *godog.DocString) error {
		r.request("POST", path, "", doc.Content, true)
		return nil
	})
	sc.Step(`^I POST to "([^"]*)" with no body under a fresh key$`, func(path string) error {
		r.request("POST", path, r.fresh(), "", false)
		return nil
	})
	sc.Step(`^I POST to "([^"]*)" with a body under a fresh key$`, func(path string) error {
		r.request("POST", path, r.fresh(), `{"x":1}`, true)
		return nil
	})
	sc.Step(`^I GET "([^"]*)"$`, func(path string) error {
		r.request("GET", path, "", "", false)
		return nil
	})
	sc.Step(`^I send the same request again under key "([^"]*)"$`, func(key string) error {
		r.send(r.again.method, r.again.path, key, r.again.body, r.again.withBody)
		return nil
	})
}

func registerRestThen(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^the HTTP answer is (\d+)$`, func(status int) error {
		if r.last.status != status {
			return fmt.Errorf("status = %d, want %d: %s", r.last.status, status, r.last.body)
		}
		return nil
	})
	sc.Step(`^the HTTP answer is (\d+) "([^"]*)"$`, func(status int, slug string) error {
		if got := r.problemSlug(); r.last.status != status || got != slug {
			return fmt.Errorf("answer = %d %q, want %d %q: %s", r.last.status, got, status, slug, r.last.body)
		}
		return nil
	})
	sc.Step(`^the HTTP answer header "([^"]*)" is "([^"]*)"$`, func(name, want string) error {
		if got := r.last.header.Get(name); !strings.HasPrefix(got, want) {
			return fmt.Errorf("header %s = %q, want %q", name, got, want)
		}
		return nil
	})
	sc.Step(`^the body member "([^"]*)" is "([^"]*)"$`, func(path, want string) error {
		if got, want := fmt.Sprint(member(r.object(), path)), r.subst(want); got != want {
			return fmt.Errorf("%s = %q, want %q: %s", path, got, want, r.last.body)
		}
		return nil
	})
	sc.Step(`^the problem type is "([^"]*)"$`, func(want string) error {
		if got, _ := r.object()["type"].(string); got != want {
			return fmt.Errorf("problem type = %q, want %q", got, want)
		}
		return nil
	})
	sc.Step(`^the HTTP answer is a replay of the first, byte for byte$`, func() error {
		if r.last.header.Get("Idempotency-Replayed") != "true" || r.last.status != r.prev.status || !bytes.Equal(r.last.body, r.prev.body) {
			return fmt.Errorf("not a replay: %d %q %s, first %d %s", r.last.status, r.last.header.Get("Idempotency-Replayed"), r.last.body, r.prev.status, r.prev.body)
		}
		return nil
	})
	sc.Step(`^the HTTP answer is not a replay$`, func() error {
		if v := r.last.header.Get("Idempotency-Replayed"); v != "" {
			return fmt.Errorf("Idempotency-Replayed = %q on an answer that ran", v)
		}
		return nil
	})
}

func registerRestLists(sc *godog.ScenarioContext, r *restWorld) {
	sc.Step(`^the list holds (\d+) items$`, func(want int) error {
		if items, _ := r.object()["items"].([]any); len(items) != want {
			return fmt.Errorf("the list holds %d items, want %d: %s", len(items), want, r.last.body)
		}
		return nil
	})
	sc.Step(`^the list has a next page$`, func() error {
		if next, _ := r.object()["nextCursor"].(string); next == "" {
			return fmt.Errorf("no nextCursor: %s", r.last.body)
		}
		return nil
	})
	sc.Step(`^the list has no next page$`, func() error {
		if next, _ := r.object()["nextCursor"].(string); next != "" {
			return fmt.Errorf("nextCursor = %q on the last page", next)
		}
		return nil
	})
	sc.Step(`^I follow the next page$`, func() error {
		next, _ := r.object()["nextCursor"].(string)
		sep := "?"
		if strings.Contains(r.again.path, "?") {
			sep = "&"
		}
		r.request("GET", r.again.path+sep+"cursor="+next, "", "", false)
		return nil
	})
}

func (r *restWorld) object() map[string]any {
	var m map[string]any
	if err := json.Unmarshal(r.last.body, &m); err != nil {
		return map[string]any{}
	}
	return m
}

// problemSlug is the last path segment of the answer's problem type; empty when the answer is not a problem.
func (r *restWorld) problemSlug() string {
	typ, _ := r.object()["type"].(string)
	return typ[strings.LastIndex(typ, "/")+1:]
}

// member reads a dotted path of an object.
func member(m map[string]any, path string) any {
	var cur any = m
	for _, part := range strings.Split(path, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[part]
	}
	return cur
}
