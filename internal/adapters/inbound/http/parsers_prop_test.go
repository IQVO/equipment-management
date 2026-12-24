package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"
	"pgregory.net/rapid"
)

// The Idempotency-Key rule is exactly: 1 to 128 bytes, every one printable ASCII.
func TestPropValidIdempotencyKeyIsOneToHundredTwentyEightPrintableBytes(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.SliceOfN(rapid.ByteRange(0, 255), 0, 140).Draw(t, "bytes")
		key := string(raw)
		want := len(raw) >= 1 && len(raw) <= 128
		for _, b := range raw {
			if b < 0x20 || b > 0x7e {
				want = false
			}
		}
		if got := validIdempotencyKey(key); got != want {
			t.Fatalf("validIdempotencyKey(%q) = %v, want %v", key, got, want)
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		key := rapid.StringMatching(`[ -~]{1,128}`).Draw(t, "printable")
		if !validIdempotencyKey(key) {
			t.Fatalf("a printable key of %d bytes was refused: %q", len(key), key)
		}
	})
}

func limitRequest(query string) *http.Request {
	return httptest.NewRequest(http.MethodGet, "/x?"+query, nil)
}

// A limit that is an integer is handed on as written, except 0, which is handed on as -1 (never the default page); no
// limit is 0; anything that is not an integer is a refusal.
func TestPropQueryLimitHandsOnIntegersAndRefusesTheRest(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(-100000, 100000).Draw(t, "n")
		got, err := queryLimit(limitRequest("limit=" + strconv.Itoa(n)))
		want := n
		if n == 0 {
			want = -1
		}
		if err != nil || got != want {
			t.Fatalf("limit=%d -> %d, %v; want %d", n, got, err, want)
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.StringMatching(`[a-zA-Z.,;:_-]{1,12}`).Draw(t, "word")
		if _, err := queryLimit(limitRequest("limit=" + url.QueryEscape(raw))); err == nil {
			t.Fatalf("limit=%q was accepted", raw)
		}
	})
	if got, err := queryLimit(limitRequest("")); err != nil || got != 0 {
		t.Fatalf("an absent limit = %d, %v; want 0", got, err)
	}
	if _, err := queryLimit(limitRequest("limit=1&limit=2")); err == nil {
		t.Fatal("a repeated limit was accepted")
	}
}

// unknownParam names the smallest query parameter outside the allowed set, and nothing when there is none.
func TestPropUnknownParamIsTheSmallestNameOutsideTheAllowedSet(t *testing.T) {
	names := rapid.StringMatching(`[a-z]{1,6}`)
	rapid.Check(t, func(t *rapid.T) {
		allowed := rapid.SliceOfN(names, 0, 4).Draw(t, "allowed")
		sent := rapid.SliceOfN(names, 0, 6).Draw(t, "sent")
		q := url.Values{}
		for _, n := range sent {
			q.Set(n, "1")
		}
		in := map[string]bool{}
		for _, a := range allowed {
			in[a] = true
		}
		var outside []string
		for n := range q {
			if !in[n] {
				outside = append(outside, n)
			}
		}
		sort.Strings(outside)
		want := ""
		if len(outside) > 0 {
			want = outside[0]
		}
		if got := unknownParam(limitRequest(q.Encode()), allowed...); got != want {
			t.Fatalf("unknownParam(%v, allowed %v) = %q, want %q", sent, allowed, got, want)
		}
	})
}

func pathRequest(raw string, withRawPath bool) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/sites/x", nil)
	if withRawPath {
		r.URL.RawPath = "/sites/" + raw
	}
	rc := chi.NewRouteContext()
	rc.URLParams.Add("site", raw)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
}

// Every spelling of an escape names one value: the decoded value of a path parameter does not depend on the case of
// the hex digits, and a value that needs no escape is itself.
func TestPropPathParamDecodesEverySpellingOfAnEscapeToOneValue(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`[A-Za-z0-9 /?#%\x{e9}\x{4e2d}.-]{1,24}`).Draw(t, "s")
		escaped := url.PathEscape(s) // upper-case hex digits
		for _, spelling := range []string{escaped, lowerHex(escaped)} {
			got, err := pathParam(pathRequest(spelling, true), "site")
			if err != nil || got != s {
				t.Fatalf("pathParam(%q) = %q, %v; want %q", spelling, got, err, s)
			}
		}
	})
}

// lowerHex lower-cases the two hex digits after every percent sign.
func lowerHex(s string) string {
	b := []byte(s)
	for i := 0; i+2 < len(b); i++ {
		if b[i] == '%' {
			b[i+1], b[i+2] = lowerByte(b[i+1]), lowerByte(b[i+2])
			i += 2
		}
	}
	return string(b)
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'F' {
		return c + 'a' - 'A'
	}
	return c
}
