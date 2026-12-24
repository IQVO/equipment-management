package http_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func TestReplayIsByteIdenticalAndMarked(t *testing.T) {
	f := newFixture(t)
	first := f.withKey("POST", "/equipment-types", jackType, "define-1")
	second := f.withKey("POST", "/equipment-types", jackType, "define-1")
	if first.status != 201 || second.status != 201 || !bytes.Equal(first.body, second.body) {
		t.Fatalf("replay differs: %d %s / %d %s", first.status, first.body, second.status, second.body)
	}
	if first.header.Get("Idempotency-Replayed") != "" || second.header.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("replayed header: first %q second %q", first.header.Get("Idempotency-Replayed"), second.header.Get("Idempotency-Replayed"))
	}
	if second.header.Get("Location") != "/equipment-types/pallet-jack" || second.header.Get("Content-Type") != "application/json" {
		t.Fatalf("replay headers = %v", second.header)
	}
	if got := f.get("/equipment-types").json(t)["items"].([]any); len(got) != 1 {
		t.Fatalf("a replay ran the command again: %d types", len(got))
	}
	if got := len(f.store.EventNames()); got != 1 {
		t.Fatalf("events after a replay = %d, want 1", got)
	}
}

func TestReplayOfAUnitRegistrationMintsOneUnit(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	body := `{"unit_code":"PJ-01","type_code":"pallet-jack"}`
	a := f.withKey("POST", "/sites/WH1/equipment-units", body, "unit-1")
	b := f.withKey("POST", "/sites/WH1/equipment-units", body, "unit-1")
	if a.status != 201 || b.status != 201 || !bytes.Equal(a.body, b.body) || b.header.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("%d %s / %d %s", a.status, a.body, b.status, b.body)
	}
	if got := f.get("/sites/WH1/equipment-units").json(t)["items"].([]any); len(got) != 1 {
		t.Fatalf("units = %d, want 1", len(got))
	}
}

func TestAReplayedTransitionIsNotApplyTwice(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	const target = "/sites/WH1/equipment-units/PJ-01/charging-starts"
	a := f.withKey("POST", target, "", "charge-1")
	b := f.withKey("POST", target, "", "charge-1")
	if a.status != 200 || b.status != 200 || !bytes.Equal(a.body, b.body) || a.json(t)["version"] != float64(2) {
		t.Fatalf("%d %s / %d %s", a.status, a.body, b.status, b.body)
	}
	// A new attempt under a new key meets the new state: that is a different request.
	if c := f.withKey("POST", target, "", "charge-2"); c.status != 409 || c.slug(t) != "illegal-transition" {
		t.Fatalf("a second attempt under a new key = %d %s", c.status, c.body)
	}
}

func TestSameKeyWithAnotherRequestIsReused(t *testing.T) {
	f := newFixture(t)
	f.withKey("POST", "/equipment-types", jackType, "k")
	for name, tc := range map[string]struct{ method, target, body string }{
		"another body":   {"POST", "/equipment-types", strings.Replace(jackType, `"Pallet jack"`, `"Other"`, 1)},
		"another path":   {"POST", "/sites/WH1/equipment-units", `{"unit_code":"A","type_code":"pallet-jack"}`},
		"another method": {"PUT", "/equipment-types/pallet-jack", jackBody + ``},
		"another query":  {"POST", "/equipment-types?x=1", jackType},
	} {
		a := f.withKey(tc.method, tc.target, tc.body, "k")
		if a.status != 409 || a.slug(t) != "idempotency-key-reused" {
			t.Fatalf("%s = %d %s", name, a.status, a.body)
		}
	}
}

func TestKeyIsRequiredOnEveryPostAndPutAndValidated(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	const unit = "/sites/WH1/equipment-units/PJ-01/"
	for _, op := range []struct{ method, target, body string }{
		{"POST", "/equipment-types", jackType},
		{"PUT", "/equipment-types/pallet-jack", `{}`},
		{"POST", "/sites/WH1/equipment-units", `{}`},
		{"POST", unit + "out-of-service-periods", `{"reason":"REPAIR"}`},
		{"POST", unit + "returns-to-service", ``},
		{"POST", unit + "defect-reports", ``},
		{"POST", unit + "charging-starts", ``},
		{"POST", unit + "charging-ends", ``},
	} {
		if a := f.do(op.method, op.target, op.body); a.status != 400 || a.slug(t) != "idempotency-key-required" {
			t.Fatalf("%s %s without a key = %d %s", op.method, op.target, a.status, a.body)
		}
	}
	for name, key := range map[string]string{"too long": strings.Repeat("k", 129), "control character": "a\tb", "non ASCII": "chave-é", "DEL": "a\x7fb", "unit separator": "a\x1fb"} {
		if a := f.withKey("POST", "/equipment-types", jackType, key); a.status != 400 || a.slug(t) != "idempotency-key-invalid" {
			t.Fatalf("key %s = %d %s", name, a.status, a.body)
		}
	}
	for _, key := range []string{"k", strings.Repeat("k", 128), "a b~!"} {
		if !inboundhttp.ValidIdempotencyKey(key) {
			t.Errorf("key %q refused", key)
		}
	}
	if inboundhttp.ValidIdempotencyKey("") {
		t.Error("an empty key is valid")
	}
}

func TestAFinalRefusalIsStoredAndReplayed(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	a := f.withKey("POST", "/equipment-types", jackType, "again")
	b := f.withKey("POST", "/equipment-types", jackType, "again")
	if a.status != 409 || a.slug(t) != "type-already-defined" || b.status != 409 || !bytes.Equal(a.body, b.body) || b.header.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("final refusal replay: %d %s / %d %s %v", a.status, a.body, b.status, b.body, b.header)
	}
}

// A unit registered for a type nobody defined yet is refused 404 type-not-found; the type may be defined later, so the
// refusal releases the key and the same request under the same key then registers the unit.
func TestARetryableRefusalIsNotStoredSoTheKeyRetriesTheWork(t *testing.T) {
	f := newFixture(t)
	const body = `{"unit_code":"PJ-01","type_code":"pallet-jack"}`
	first := f.withKey("POST", "/sites/WH1/equipment-units", body, "late")
	if first.status != 404 || first.slug(t) != "type-not-found" {
		t.Fatalf("first = %d %s", first.status, first.body)
	}
	f.defineJack()
	second := f.withKey("POST", "/sites/WH1/equipment-units", body, "late")
	if second.status != 201 || second.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry under the released key = %d %s", second.status, second.body)
	}
	// A different body under a released key is a new request, not a reuse.
	other := f.withKey("POST", "/sites/WH1/equipment-units", `{"unit_code":"PJ-02","type_code":"ghost"}`, "released")
	again := f.withKey("POST", "/sites/WH1/equipment-units", `{"unit_code":"PJ-02","type_code":"pallet-jack"}`, "released")
	if other.status != 404 || again.status != 201 {
		t.Fatalf("released key reuse = %d / %d %s", other.status, again.status, again.body)
	}
}

// failingEvents refuses the append, so the command fails after its row was saved.
type failingEvents struct{ err error }

func (e failingEvents) Append(context.Context, ...ports.Event) error { return e.err }

func TestAServerErrorIsNeverStoredAndRollsTheCommandBack(t *testing.T) {
	boom := errors.New("disk on fire")
	f := newFixtureWith(t, func(d *usecases.Deps, _ *inboundhttp.Server) { d.Events = failingEvents{boom} })
	a := f.withKey("POST", "/equipment-types", jackType, "five")
	b := f.withKey("POST", "/equipment-types", jackType, "five")
	for _, x := range []answer{a, b} {
		if x.status != 500 || x.slug(t) != "internal-error" || strings.Contains(string(x.body), "disk on fire") || x.header.Get("Idempotency-Replayed") != "" {
			t.Fatalf("5xx answer = %d %s", x.status, x.body)
		}
	}
	if got := f.get("/equipment-types").json(t)["items"].([]any); len(got) != 0 {
		t.Fatalf("a failed command left %d types", len(got))
	}
}

func TestARouterWithoutAStoreRefusesToBuild(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter built a router with no idempotency store")
		}
	}()
	inboundhttp.NewRouter(&inboundhttp.Server{})
}

func TestARouterWithoutTheServiceRefusesToBuild(t *testing.T) {
	f := newFixture(t)
	defer func() {
		if recover() == nil {
			t.Fatal("NewRouter built a router with no service")
		}
	}()
	inboundhttp.NewRouter(&inboundhttp.Server{Idempotency: f.srv.Idempotency, UoW: f.srv.UoW})
}

func TestEveryCommandRouteIsWrappedByTheKeyMiddleware(t *testing.T) {
	want := []string{"defineType", "redefineType", "registerUnit", "takeUnitOutOfService", "returnUnitToService", "reportDefect", "startCharging", "endCharging",
		"publishTemplate", "submitInspection", "signOn", "signOff", "changeSitePolicy"}
	got := inboundhttp.KeyedOperations()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("keyed operations = %v, want %v", got, want)
	}
	for _, op := range inboundhttp.Operations() {
		isWrite := op.Method == http.MethodPost || op.Method == http.MethodPut
		keyed := false
		for _, k := range got {
			keyed = keyed || k == op.ID
		}
		if isWrite != keyed {
			t.Errorf("%s %s: write=%v keyed=%v", op.Method, op.Pattern, isWrite, keyed)
		}
	}
}

// The middleware is generic over the route: the same key and path under another method is a different request.
func TestTheFingerprintIncludesTheMethod(t *testing.T) {
	f := newFixture(t)
	h := inboundhttp.KeyMiddleware(f.store.Idempotency(), f.store, f.clock.Now)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	send := func(method string) int {
		req := httptest.NewRequest(method, "/anything", strings.NewReader("{}"))
		req.Header.Set("Idempotency-Key", "same-key")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if first, other := send(http.MethodPost), send(http.MethodPut); first != 201 || other != 409 {
		t.Fatalf("POST then PUT under one key = %d, %d; want 201, 409", first, other)
	}
}

// RETRYABLE is the class of every refusal a later request can change; the rest are FINAL. This is the reviewed table:
// a class moved in the catalogue must move here with its reason.
var retryableSlugs = map[string]bool{
	// the type or unit may be defined or registered later
	"not-found": true, "type-not-found": true,
	// the state moved under the caller, or moves again
	"concurrent-update": true, "no-change": true, "already-out-of-service": true, "not-out-of-service": true, "illegal-transition": true,
	// the previous checklist version may be published next
	"template-version-gap": true,
	// the unit's status, its type and the version the type pins all move; nothing commits on these refusals
	"inspection-not-required": true, "unit-out-of-service": true, "unit-in-use": true, "unit-not-available": true, "template-version-stale": true,
	// a sign-on's refusals depend on a pass, a licence copy or another session that can change
	"inspection-required": true, "associate-already-signed-on": true, "licence-missing": true, "licence-expired": true, "licence-not-yet-valid": true,
	// the licence feed may start
	"licence-feed-not-live": true,
}

func TestOnlyTheRefusalsALaterRequestCanChangeAreRetryable(t *testing.T) {
	for _, e := range inboundhttp.Catalogue() {
		want := "FINAL"
		if retryableSlugs[e.Slug] {
			want = "RETRYABLE"
		}
		if e.Class != want {
			t.Errorf("%s has class %s, want %s", e.Slug, e.Class, want)
		}
	}
}

// failOnceUnits answers repository.ErrConcurrentUpdate on the first Save, like a lost optimistic race.
type failOnceUnits struct {
	ports.UnitRepo
	failed bool
}

func (r *failOnceUnits) Save(ctx context.Context, u *equipment.Unit, expected int64) error {
	if !r.failed {
		r.failed = true
		return repository.ErrConcurrentUpdate
	}
	return r.UnitRepo.Save(ctx, u, expected)
}

func TestConcurrentUpdateReleasesTheKeySoTheRetryExecutes(t *testing.T) {
	f := newFixtureWith(t, func(d *usecases.Deps, _ *inboundhttp.Server) { d.Units = &failOnceUnits{UnitRepo: d.Units} })
	f.defineJack()
	const body = `{"unit_code":"PJ-01","type_code":"pallet-jack"}`
	first := f.withKey("POST", "/sites/WH1/equipment-units", body, "race")
	if first.status != 409 || first.slug(t) != "concurrent-update" {
		t.Fatalf("first = %d %s", first.status, first.body)
	}
	second := f.withKey("POST", "/sites/WH1/equipment-units", body, "race")
	if second.status != 201 || second.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry = %d replayed=%q %s", second.status, second.header.Get("Idempotency-Replayed"), second.body)
	}
}

// A redefinition refused as "nothing changed" releases the key: once another request changes the type, the same request
// under the same key is a change and must execute.
func TestNoChangeReleasesTheKeySoTheRetryAfterAnotherChangeSucceeds(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	same := `{"name":"Pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet","access:floor"],"limits":{"max_load_kg":2000,"positions":2},"version":1}`
	first := f.withKey("PUT", "/equipment-types/pallet-jack", same, "same")
	if first.status != 409 || first.slug(t) != "no-change" {
		t.Fatalf("first = %d %s", first.status, first.body)
	}
	if a := f.put("/equipment-types/pallet-jack", `{"name":"Renamed","class":"MOBILE_AID","version":1}`); a.status != 200 {
		t.Fatalf("change = %d %s", a.status, a.body)
	}
	// Version 2 now: the same body (version 1) is stale, a different refusal, and still not a replay of the first one.
	second := f.withKey("PUT", "/equipment-types/pallet-jack", same, "same")
	if second.status != 409 || second.slug(t) != "concurrent-update" || second.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry = %d replayed=%q %s", second.status, second.header.Get("Idempotency-Replayed"), second.body)
	}
}

var _ = shared.UnitID("")
