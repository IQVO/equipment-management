package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// t0 is "now" in the tests: Sunday 2026-12-20 at noon UTC.
var t0 = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

// seen records every (method, route pattern, status) any test of the package made the router answer, for
// TestEveryStatusTheRouterAnsweredIsDeclaredForItsOperation.
var (
	seenMu sync.Mutex
	seen   = map[[3]string]bool{}
)

func recordStatus(method, route string, status int, _ time.Duration) {
	seenMu.Lock()
	defer seenMu.Unlock()
	seen[[3]string{method, route, strconv.Itoa(status)}] = true
}

type fixture struct {
	t     *testing.T
	store *memory.Store
	clock *memory.FixedClock
	svc   *usecases.Service
	srv   *inboundhttp.Server
	h     http.Handler
}

func newFixture(t *testing.T) *fixture { return newFixtureWith(t, nil) }

// newFixtureWith builds the router over the in-memory twin; adjust may swap a port or a field of the server.
func newFixtureWith(t *testing.T, adjust func(*usecases.Deps, *inboundhttp.Server)) *fixture {
	t.Helper()
	s := memory.NewStore()
	clock := memory.NewFixedClock(t0)
	deps := usecases.Deps{
		Types: s.Types(), Units: s.Units(), Templates: s.Templates(), Inspections: s.Inspections(), Policies: s.Policies(),
		Sessions: s.Sessions(), Licences: s.Licences(), Feed: s.Feed(), UoW: s, Clock: clock, Ids: memory.NewSeqIds(), Events: s,
	}
	srv := &inboundhttp.Server{Idempotency: s.Idempotency(), UoW: s, Now: clock.Now, Observe: recordStatus}
	if adjust != nil {
		adjust(&deps, srv)
	}
	svc := usecases.NewService(deps)
	srv.Service = svc
	return &fixture{t: t, store: s, clock: clock, svc: svc, srv: srv, h: inboundhttp.NewRouter(srv)}
}

type answer struct {
	status int
	header http.Header
	body   []byte
}

func (a answer) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(a.body, &m); err != nil {
		t.Fatalf("body is not a JSON object: %v: %s", err, a.body)
	}
	return m
}

const problemBase = "https://errors.equipment-management.warehouse-systems.dev/"

// slug returns the problem slug of the answer, failing when it is not a problem+json document.
func (a answer) slug(t *testing.T) string {
	t.Helper()
	if ct := a.header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type = %q, want application/problem+json (status %d, body %s)", ct, a.status, a.body)
	}
	m := a.json(t)
	typ, _ := m["type"].(string)
	if !strings.HasPrefix(typ, problemBase) {
		t.Fatalf("problem type = %q", typ)
	}
	if int(m["status"].(float64)) != a.status {
		t.Fatalf("problem status %v != HTTP status %d", m["status"], a.status)
	}
	return strings.TrimPrefix(typ, problemBase)
}

func (f *fixture) do(method, target string, body string, headers ...string) answer {
	f.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, target, rd)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	if body != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if req.Header.Get("Content-Type") == noContentType {
		req.Header.Del("Content-Type")
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return answer{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

// noContentType, as the value of a Content-Type header pair, sends the request without one.
const noContentType = "<none>"

var (
	keyMu  sync.Mutex
	keySeq int
)

func nextKey(prefix string) string {
	keyMu.Lock()
	defer keyMu.Unlock()
	keySeq++
	return prefix + strconv.Itoa(keySeq)
}

// post sends a POST with a fresh Idempotency-Key.
func (f *fixture) post(target, body string) answer {
	f.t.Helper()
	return f.do(http.MethodPost, target, body, "Idempotency-Key", nextKey("k-"))
}

func (f *fixture) put(target, body string) answer {
	f.t.Helper()
	return f.do(http.MethodPut, target, body, "Idempotency-Key", nextKey("p-"))
}

func (f *fixture) get(target string) answer { f.t.Helper(); return f.do(http.MethodGet, target, "") }

func (f *fixture) withKey(method, target, body, key string) answer {
	f.t.Helper()
	return f.do(method, target, body, "Idempotency-Key", key)
}

func itoa(n int) string { return strconv.Itoa(n) }

// The definitions the tests share. A powered truck pins a checklist, which the routes of this change cannot publish:
// publishTemplate does it through the use cases.
const (
	jackType = `{"code":"pallet-jack","name":"Pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet","access:FLOOR"],"limits":{"max_load_kg":2000,"positions":2}}`
	jackBody = `{"name":"Pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet","access:FLOOR"],"limits":{"max_load_kg":2000,"positions":2}}`
	cartType = `{"code":"tote-cart","name":"Tote cart","class":"DEVICE"}`
	reachDef = `{"code":"reach-truck","name":"Reach truck","class":"POWERED_TRUCK","capabilities":["access:LIFT_HIGH"],"limits":{"max_load_kg":2500,"max_lift_height_m":9.5,"positions":1},` +
		`"licence_qualification":"reach-truck","requires_pre_use_check":true,"checklist_template_id":"pre-use","checklist_template_version":1}`
)

func (f *fixture) defineJack() {
	f.t.Helper()
	if a := f.post("/equipment-types", jackType); a.status != 201 {
		f.t.Fatalf("define the jack: %d %s", a.status, a.body)
	}
}

func (f *fixture) registerJack(site, code string) answer {
	f.t.Helper()
	return f.post("/sites/"+site+"/equipment-units", `{"unit_code":"`+code+`","type_code":"pallet-jack"}`)
}

// jackUnit defines the jack type (once) and registers one unit of it at WH1.
func (f *fixture) jackUnit(code string) {
	f.t.Helper()
	if a := f.get("/equipment-types/pallet-jack"); a.status == 404 {
		f.defineJack()
	}
	if a := f.registerJack("WH1", code); a.status != 201 {
		f.t.Fatalf("register %s: %d %s", code, a.status, a.body)
	}
}

// publishTemplate publishes version 1 of the checklist "pre-use" through the use cases (this change has no route).
func (f *fixture) publishTemplate() {
	f.t.Helper()
	_, err := f.svc.PublishTemplate(context.Background(), usecases.TemplateInput{
		ID: "pre-use", Version: 1, Title: "Pre-use", Items: []usecases.ItemInput{{Code: "horn", Text: "Does the horn work?", Required: true}},
	})
	if err != nil {
		f.t.Fatalf("publish the template: %v", err)
	}
}
