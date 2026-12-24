package http_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// jsonOfSize is a JSON object of exactly n bytes (an unknown field, so a body that is read and parsed is a 400, never
// a success).
func jsonOfSize(n int) string {
	const frame = `{"pad":""}`
	return `{"pad":"` + strings.Repeat("a", n-len(frame)) + `"}`
}

const bodyLimit = 64 << 10

func TestABodyOverTheLimitIs413AndOneAtTheLimitIsRead(t *testing.T) {
	f := newFixture(t)
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		target := "/equipment-types"
		if method == http.MethodPut {
			target += "/pallet-jack"
		}
		send := func(body string) answer {
			return f.do(method, target, body, "Idempotency-Key", "size-"+method+itoa(len(body)))
		}
		if a := send(jsonOfSize(bodyLimit)); a.status != 400 || a.slug(t) != "malformed-request-body" {
			t.Errorf("%s of exactly the limit = %d %.120s, want it read (400 malformed-request-body)", method, a.status, a.body)
		}
		if a := send(jsonOfSize(bodyLimit + 1)); a.status != 413 || a.slug(t) != "payload-too-large" {
			t.Errorf("%s one byte over the limit = %d %.120s, want 413 payload-too-large", method, a.status, a.body)
		}
		if a := send(jsonOfSize(5 * bodyLimit)); a.status != 413 {
			t.Errorf("%s of five times the limit = %d, want 413", method, a.status)
		}
	}
}

// A body of unknown length (chunked) is bounded by what is read, not by a header.
func TestAChunkedBodyIsBoundedByWhatIsRead(t *testing.T) {
	f := newFixture(t)
	send := func(n int) answer {
		req := httptest.NewRequest(http.MethodPost, "/equipment-types", strings.NewReader(jsonOfSize(n)))
		req.ContentLength = -1
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "chunked-"+itoa(n))
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		return answer{status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
	}
	if a := send(bodyLimit); a.status != 400 {
		t.Errorf("a chunked body of exactly the limit = %d %.100s, want it read (400)", a.status, a.body)
	}
	if a := send(bodyLimit + 1); a.status != 413 {
		t.Errorf("a chunked body one byte over = %d %.100s, want 413", a.status, a.body)
	}
}

// A body that declares its length over the limit is refused without being read.
func TestADeclaredLengthOverTheLimitIs413(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodPost, "/equipment-types", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "declared")
	req.ContentLength = 1 << 30
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != 413 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

// A refused body is not an answer to remember: the same key with a good body executes.
func TestARefusedBodyDoesNotRecordItsKey(t *testing.T) {
	f := newFixture(t)
	if a := f.withKey("POST", "/equipment-types", jsonOfSize(bodyLimit+1), "k413"); a.status != 413 {
		t.Fatalf("oversized = %d", a.status)
	}
	if a := f.withKey("POST", "/equipment-types", jackType, "k413"); a.status != 201 || a.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry of an oversized body under its key = %d replayed=%q %s", a.status, a.header.Get("Idempotency-Replayed"), a.body)
	}
	if a := f.do("POST", "/equipment-types", cartType, "Idempotency-Key", "k415", "Content-Type", "text/plain"); a.status != 415 {
		t.Fatalf("text/plain = %d", a.status)
	}
	if a := f.withKey("POST", "/equipment-types", cartType, "k415"); a.status != 201 || a.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("the retry of a refused media type under its key = %d replayed=%q %s", a.status, a.header.Get("Idempotency-Replayed"), a.body)
	}
}

func TestOnlyJSONBodiesAreAcceptedOnPostAndPut(t *testing.T) {
	f := newFixture(t)
	n := 0
	for ct, want := range map[string]int{
		"text/plain": 415, "application/x-www-form-urlencoded": 415, "application/problem+json": 415, "application/jsonx": 415,
		"application/json; charset=latin1": 415, ";;": 415, noContentType: 415,
		"application/json": 201, "application/json; charset=utf-8": 201, "Application/JSON": 201, "application/json;charset=UTF-8": 201,
	} {
		n++
		a := f.do("POST", "/equipment-types", `{"code":"t`+itoa(n)+`","name":"T","class":"DEVICE"}`, "Idempotency-Key", "ct-"+ct, "Content-Type", ct)
		if a.status != want {
			t.Errorf("Content-Type %q = %d %.100s, want %d", ct, a.status, a.body, want)
		}
		if want == 415 && a.slug(t) != "unsupported-media-type" {
			t.Errorf("Content-Type %q slug = %s", ct, a.slug(t))
		}
	}
	if put := f.do("PUT", "/equipment-types/pallet-jack", `{}`, "Idempotency-Key", "put-ct", "Content-Type", "text/plain"); put.status != 415 {
		t.Errorf("PUT text/plain = %d", put.status)
	}
}

// A command with no body takes no Content-Type.
func TestARequestWithoutABodyNeedsNoContentType(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	if a := f.do("POST", "/sites/WH1/equipment-units/PJ-01/charging-starts", "", "Idempotency-Key", "charge", "Content-Type", "text/plain"); a.status != 200 {
		t.Fatalf("charge without a body = %d %s", a.status, a.body)
	}
}

// Every answer of the API, problems, probes, replays and a recovered panic included, forbids sniffing and caching.
func TestEveryAnswerForbidsSniffingAndCaching(t *testing.T) {
	f := newFixtureWith(t, func(_ *usecases.Deps, s *inboundhttp.Server) {
		s.Metrics = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("# ok\n")) })
	})
	f.defineJack()
	f.withKey("POST", "/equipment-types", cartType, "again")
	cases := map[string]answer{
		"healthz":   f.get("/healthz"),
		"readyz":    f.get("/readyz"),
		"metrics":   f.get("/metrics"),
		"list":      f.get("/equipment-types"),
		"created":   f.post("/equipment-types", strings.Replace(cartType, "tote-cart", "tote-bin", 1)),
		"replay":    f.withKey("POST", "/equipment-types", cartType, "again"),
		"404":       f.get("/nowhere"),
		"405":       f.do("DELETE", "/equipment-types/pallet-jack", ""),
		"400 query": f.get("/equipment-types?limit=x"),
		"413":       f.withKey("POST", "/equipment-types", jsonOfSize(bodyLimit+1), "big"),
		"415":       f.do("POST", "/equipment-types", "{}", "Idempotency-Key", "ct", "Content-Type", "text/plain"),
		"nul path":  f.get("/sites/WH%001/equipment-units"),
	}
	for name, a := range cases {
		if got := a.header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s (%d): X-Content-Type-Options = %q", name, a.status, got)
		}
		if got := a.header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s (%d): Cache-Control = %q", name, a.status, got)
		}
	}
	if a := cases["replay"]; a.header.Get("Idempotency-Replayed") != "true" {
		t.Errorf("the replay case is not a replay: %v", a.header)
	}
}

// The site is validated at the edge with the domain rule, before any use case: 1..64 bytes of valid UTF-8, no control
// character, no surrounding whitespace.
func TestSiteEdgeValidationTable(t *testing.T) {
	f := newFixture(t)
	for name, tc := range map[string]struct {
		path string // the escaped path segment
		ok   bool
	}{
		"plain":              {"WH1", true},
		"unicode":            {url.PathEscape("Lisboa-Sé"), true},
		"64 bytes":           {strings.Repeat("a", 64), true},
		"65 bytes":           {strings.Repeat("a", 65), false},
		"multi-byte over 64": {url.PathEscape(strings.Repeat("é", 33)), false},
		"newline":            {"WH%0A1", false},
		"tab":                {"WH%091", false},
		"DEL":                {"WH%7F1", false},
		"C1 control":         {"WH%C2%851", false},
		"invalid UTF-8":      {"WH%FF1", false},
		"leading space":      {"%20WH1", false},
		"trailing space":     {"WH1%20", false},
		"only space":         {"%20", false},
	} {
		t.Run(name, func(t *testing.T) {
			f.t = t
			for _, target := range []string{"/sites/" + tc.path + "/equipment-units", "/sites/" + tc.path + "/equipment-units/PJ-01"} {
				assertSite(t, tc.ok, f.get(target), "GET "+target)
			}
			assertSite(t, tc.ok, f.post("/sites/"+tc.path+"/equipment-units", `{}`), "POST /sites/"+tc.path+"/equipment-units")
			assertSite(t, tc.ok, f.post("/sites/"+tc.path+"/equipment-units/PJ-01/charging-starts", ``), "POST charging-starts at "+tc.path)
		})
	}
}

// assertSite checks an answer is a refusal of the site (400 invalid-path-parameter) when the site is invalid, and
// anything but that refusal when it is valid.
func assertSite(t *testing.T, ok bool, a answer, what string) {
	t.Helper()
	refused := a.status == 400 && strings.Contains(string(a.body), "/invalid-path-parameter\"")
	if ok && refused {
		t.Errorf("%s was refused: %s", what, a.body)
	}
	if !ok && !refused {
		t.Errorf("%s = %d %s, want 400 invalid-path-parameter", what, a.status, a.body)
	}
}

// A percent-escaped {site} means the same site however the escape is spelled: chi hands a handler the RAW path segment
// when the request carries a RawPath (lower-case hex, an escaped slash).
func TestASiteIsTheSameWhateverTheCaseOfItsPercentEscapes(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	upper := f.post("/sites/Caf%C3%A9/equipment-units", `{"unit_code":"PJ-01","type_code":"pallet-jack"}`)
	if upper.status != 201 || upper.json(t)["site"] != "Café" {
		t.Fatalf("upper-case escape = %d %s", upper.status, upper.body)
	}
	if loc := upper.header.Get("Location"); loc != "/sites/Caf%C3%A9/equipment-units/PJ-01" {
		t.Fatalf("Location = %q", loc)
	}
	for _, spelling := range []string{"Caf%c3%a9", "Caf%C3%A9", "Caf%c3%A9", "Caf%C3%a9", "Café"} {
		got := f.get("/sites/" + spelling + "/equipment-units/PJ-01")
		if got.status != 200 || got.json(t)["site"] != "Café" {
			t.Errorf("spelling %q names another site: %d %s", spelling, got.status, got.body)
		}
	}
}

// An escaped slash is a character of the site, not a separator, in either case of its hex.
func TestAnEscapedSlashIsPartOfTheSite(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	a := f.post("/sites/a%2Fb/equipment-units", `{"unit_code":"PJ-01","type_code":"pallet-jack"}`)
	if a.status != 201 || a.json(t)["site"] != "a/b" || a.header.Get("Location") != "/sites/a%2Fb/equipment-units/PJ-01" {
		t.Fatalf("register on a%%2Fb = %d %v %s", a.status, a.header, a.body)
	}
	for _, spelling := range []string{"a%2Fb", "a%2fb"} {
		if got := f.get("/sites/" + spelling + "/equipment-units/PJ-01"); got.status != 200 || got.json(t)["site"] != "a/b" {
			t.Errorf("spelling %q = %d %s", spelling, got.status, got.body)
		}
	}
}

func TestAControlCharacterInASiteIsRefusedInEitherCaseOfItsEscape(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"/sites/a%7Fb/equipment-units", "/sites/a%7fb/equipment-units", "/sites/a%0Ab/equipment-units", "/sites/a%0ab/equipment-units", "/sites/a%1f/equipment-units", "/sites/a%C2%85/equipment-units", "/sites/a%c2%85/equipment-units"} {
		a := f.get(p)
		if a.status != 400 || a.slug(t) != "invalid-path-parameter" {
			t.Errorf("GET %s = %d %s, want 400 invalid-path-parameter", p, a.status, a.body)
		}
		if w := f.post(p, `{}`); w.status != 400 {
			t.Errorf("POST %s = %d, want 400", p, w.status)
		}
	}
}

// {code} is decoded too: an escaped letter is the letter, an escaped slash is no code.
func TestACodeIsDecodedLikeASite(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	if a := f.get("/sites/WH1/equipment-units/%50J-01"); a.status != 200 || a.json(t)["unit_code"] != "PJ-01" {
		t.Errorf("code %%50J-01 = %d %s", a.status, a.body)
	}
	if a := f.get("/sites/WH1/equipment-units/%70j-01"); a.status != 404 {
		t.Errorf("code %%70j-01 (lower-case p is another code) = %d %s", a.status, a.body)
	}
	if a := f.get("/equipment-types/%70allet-jack"); a.status != 200 || a.json(t)["code"] != "pallet-jack" {
		t.Errorf("type %%70allet-jack = %d %s", a.status, a.body)
	}
	if a := f.get("/sites/WH1/equipment-units/PJ-01%2F"); a.status != 400 || a.slug(t) != "invalid-path-parameter" {
		t.Errorf("code with an escaped slash = %d %s", a.status, a.body)
	}
}

// A segment that cannot be unescaped is refused as a bad path parameter (net/http answers such a request itself before
// the router; a handler reached by another way must still not take it raw).
func TestASegmentThatCannotBeUnescapedIsRefused(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/sites/WH1/equipment-units", nil)
	req.URL.Path = "/sites/a%zz/equipment-units"
	req.URL.RawPath = "/sites/a%zz/equipment-units"
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

func TestNULAnywhereIsAClientErrorBeforeTheKeyIsRecorded(t *testing.T) {
	f := newFixture(t)
	for name, tc := range map[string]struct {
		target, body string
		status       int
		slug         string
	}{
		"NUL in the path":        {"/sites/WH%001/equipment-units", `{"unit_code":"A","type_code":"x"}`, 404, "not-found"},
		"NUL escape in the body": {"/equipment-types", strings.Replace(cartType, "Tote cart", `T\u0000t`, 1), 400, "malformed-request-body"},
		"raw NUL in the body":    {"/equipment-types", strings.Replace(cartType, "Tote cart", "T\x00t", 1), 400, "malformed-request-body"},
		"NUL in the query":       {"/equipment-types?class=%00", "", 400, "malformed-request-body"},
	} {
		a := f.withKey("POST", tc.target, tc.body, "nul-"+name)
		if tc.body == "" {
			a = f.get(tc.target)
		}
		if a.status != tc.status || a.slug(t) != tc.slug {
			t.Errorf("%s = %d %s", name, a.status, a.body)
		}
	}
	if a := f.withKey("POST", "/equipment-types", cartType, "nul-NUL escape in the body"); a.header.Get("Idempotency-Replayed") != "" || a.status != 201 {
		t.Fatalf("a request rejected for a NUL recorded its key: %d %v", a.status, a.header)
	}
	// An escaped backslash does not hide the NUL escape that follows it, and one before the text u0000 is no NUL.
	if a := f.post("/equipment-types", strings.Replace(jackType, `"Pallet jack"`, `"a\\\u0000b"`, 1)); a.status != 400 || a.slug(t) != "malformed-request-body" {
		t.Fatalf("an escaped backslash then \\u0000 = %d %s", a.status, a.body)
	}
	if a := f.post("/equipment-types", strings.Replace(jackType, `"Pallet jack"`, `"a\\u0000b"`, 1)); a.status != 201 {
		t.Fatalf("a backslash and the text u0000 = %d %s", a.status, a.body)
	}
}

func TestBadPercentEncodingInTheQueryIsRefused(t *testing.T) {
	f := newFixture(t)
	if a := f.get("/equipment-types?class=%zz"); a.status != 400 || a.slug(t) != "invalid-query-parameter" {
		t.Fatalf("= %d %s", a.status, a.body)
	}
}

func TestTrailingDataAfterTheBodyIsRefused(t *testing.T) {
	f := newFixture(t)
	if a := f.post("/equipment-types", jackType+` {}`); a.status != 400 || a.slug(t) != "malformed-request-body" {
		t.Fatalf("= %d %s", a.status, a.body)
	}
}

func TestMethodNotAllowedNamesTheAllowedMethods(t *testing.T) {
	f := newFixture(t)
	a := f.do(http.MethodDelete, "/equipment-types/pallet-jack", "")
	if a.status != 405 || a.header.Get("Allow") != "GET, PUT" || a.slug(t) != "method-not-allowed" {
		t.Fatalf("405 = %d Allow %q", a.status, a.header.Get("Allow"))
	}
	if b := f.do(http.MethodPut, "/equipment-types", "{}"); b.status != 405 || b.header.Get("Allow") != "GET, POST" {
		t.Fatalf("PUT on the collection = %d Allow %q", b.status, b.header.Get("Allow"))
	}
	if c := f.get("/sites/WH1/equipment-units/PJ-01/charging-starts"); c.status != 405 || c.header.Get("Allow") != "POST" {
		t.Fatalf("GET on a command = %d Allow %q", c.status, c.header.Get("Allow"))
	}
}

func TestUnknownPathIsAProblem(t *testing.T) {
	f := newFixture(t)
	if a := f.get("/nowhere"); a.status != 404 || a.slug(t) != "not-found" {
		t.Fatalf("= %d %s", a.status, a.body)
	}
}

// A command that takes no body refuses one whatever its type and size: it is never read as a document.
func TestACommandThatTakesNoBodyRefusesOneOfAnyKind(t *testing.T) {
	f := newFixture(t)
	f.jackUnit("PJ-01")
	const target = "/sites/WH1/equipment-units/PJ-01/charging-starts"
	for name, h := range map[string][]string{
		"text":  {"Content-Type", "text/plain"},
		"json":  {"Content-Type", "application/json"},
		"empty": {"Content-Type", noContentType},
	} {
		for i, body := range []string{"x", "{}", jsonOfSize(bodyLimit + 1)} {
			if a := f.do("POST", target, body, append(h, "Idempotency-Key", "nobody-"+name+itoa(i))...); a.status != 400 || a.slug(t) != "malformed-request-body" {
				t.Errorf("%s body of %d bytes = %d %.100s, want 400 malformed-request-body", name, len(body), a.status, a.body)
			}
		}
	}
	if a := f.get("/sites/WH1/equipment-units/PJ-01"); a.json(t)["status"] != "AVAILABLE" {
		t.Fatalf("a refused command changed the unit: %s", a.body)
	}
}

// The extra-property probe: a valid body with one member the schema does not name is refused the same way by every
// route that takes a body (the schemas say `additionalProperties: false`, so the spec and the reader agree), and the
// refusal changes nothing.
func TestEveryBodyRouteRefusesAValidBodyWithOneExtraProperty(t *testing.T) {
	f := newFixture(t)
	f.defineJack()
	f.jackUnit("PJ-01")
	for name, c := range map[string]struct{ method, target, body string }{
		"defineType":           {"POST", "/equipment-types", `{"code":"cart","name":"Cart","class":"MOBILE_AID","extra":1}`},
		"redefineType":         {"PUT", "/equipment-types/pallet-jack", `{"name":"Jack","class":"MOBILE_AID","version":1,"extra":1}`},
		"registerUnit":         {"POST", "/sites/WH1/equipment-units", `{"unit_code":"PJ-09","type_code":"pallet-jack","extra":1}`},
		"takeUnitOutOfService": {"POST", "/sites/WH1/equipment-units/PJ-01/out-of-service-periods", `{"reason":"REPAIR","extra":1}`},
		"publishTemplate":      {"PUT", templatePath("pre-use", 1), `{"title":"T","items":[{"item_code":"horn","text":"Horn","required":true}],"extra":1}`},
		"submitInspection":     {"POST", "/sites/WH1/equipment-units/PJ-01/inspections", `{"associate_id":"A-1","template_version":1,"answers":{},"extra":1}`},
		"signOn":               {"POST", "/sites/WH1/equipment-units/PJ-01/sessions", `{"associate_id":"A-1","extra":1}`},
		"signOff":              {"POST", "/equipment-sessions/" + memory.SeqSessionID(1).String() + "/sign-offs", `{"reason_code":"OPERATOR","extra":1}`},
		"changePolicy":         {"PUT", "/sites/WH1/equipment-policy", `{"licence_check":false,"pre_use_gate":false,"inspection_validity_hours":8,"session_max_hours":12,"version":0,"extra":1}`},
	} {
		a := f.withKey(c.method, c.target, c.body, "extra-"+name)
		if a.status != 400 || a.slug(t) != "malformed-request-body" {
			t.Errorf("%s with an extra property = %d %.120s, want 400 malformed-request-body", name, a.status, a.body)
		}
	}
	if a := f.get("/sites/WH1/equipment-units/PJ-01"); a.json(t)["status"] != "AVAILABLE" {
		t.Fatalf("a refused request changed the unit: %s", a.body)
	}
	if a := f.get("/equipment-types/cart"); a.status != 404 {
		t.Fatalf("a refused definition created a type: %d", a.status)
	}
	if a := f.get(templatePath("pre-use", 1)); a.status != 404 {
		t.Fatalf("a refused publication stored a version: %d", a.status)
	}
	if a := f.get("/sites/WH1/equipment-policy"); a.json(t)["version"] != float64(0) {
		t.Fatalf("a refused replacement stored a policy: %s", a.body)
	}
}
