package http

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"
	"pgregory.net/rapid"
)

func versionRequest(raw string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("version", raw)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
}

// A checklist version in a path is exactly the canonical decimal spelling of a whole number from 1 to 2147483647: one
// version has one spelling, and nothing outside the range (or spelled another way) names a version.
func TestPropTemplateVersionIsTheCanonicalDecimalFromOneToTheInt4Maximum(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, math.MaxInt32).Draw(t, "n")
		got, err := pathTemplateVersion(versionRequest(strconv.Itoa(n)))
		if err != nil || got != n {
			t.Fatalf("version %d = %d, %v", n, got, err)
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, math.MaxInt32).Draw(t, "n")
		for _, raw := range []string{"0" + strconv.Itoa(n), "+" + strconv.Itoa(n), "-" + strconv.Itoa(n), " " + strconv.Itoa(n), strconv.Itoa(n) + " ", strconv.Itoa(n) + ".0", "0x" + strconv.FormatInt(int64(n), 16), strconv.Itoa(n) + "e0"} {
			if got, err := pathTemplateVersion(versionRequest(raw)); err == nil {
				t.Fatalf("%q was read as version %d", raw, got)
			}
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.Int64Range(math.MaxInt32+1, math.MaxInt64).Draw(t, "n")
		if got, err := pathTemplateVersion(versionRequest(strconv.FormatInt(n, 10))); err == nil {
			t.Fatalf("%d is beyond the int4 range and was read as %d", n, got)
		}
	})
	for _, raw := range []string{"", "0", "00", "-0", "x", "١٢", "99999999999999999999999999"} {
		if _, err := pathTemplateVersion(versionRequest(raw)); err == nil {
			t.Fatalf("%q was accepted as a version", raw)
		}
	}
}

// An associate id filter is a valid associate id in its canonical spelling, or a refusal of the filter; an absent one is
// no filter and an empty one is a refusal.
func TestPropAssociateFilterIsTheCanonicalIdOrARefusal(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.StringMatching(`[A-Za-z0-9._-]{1,64}`).Draw(t, "id")
		got, err := queryAssociateID(limitRequest("associate_id="+url.QueryEscape(raw)), "associate_id")
		if err != nil || got != raw {
			t.Fatalf("associate_id=%q = %q, %v", raw, got, err)
		}
		for _, bad := range []string{" " + raw, raw + " ", raw + "\t"} {
			if _, err := queryAssociateID(limitRequest("associate_id="+url.QueryEscape(bad)), "associate_id"); err == nil {
				t.Fatalf("associate_id=%q was accepted: not canonical", bad)
			}
		}
	})
	if got, err := queryAssociateID(limitRequest(""), "associate_id"); err != nil || got != "" {
		t.Fatalf("no filter = %q, %v", got, err)
	}
	for _, q := range []string{"associate_id=", "associate_id=%07", "associate_id=a&associate_id=b"} {
		if _, err := queryAssociateID(limitRequest(q), "associate_id"); err == nil {
			t.Fatalf("%q was accepted", q)
		}
	}
}
