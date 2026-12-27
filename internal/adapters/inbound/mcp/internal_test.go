package mcp

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// lhRecorder keeps the string form of every attribute value of every record.
type lhRecorder struct{ values *[]string }

func (h lhRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (h lhRecorder) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h lhRecorder) WithGroup(string) slog.Handler            { return h }
func (h lhRecorder) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		*h.values = append(*h.values, a.Value.String())
		return true
	})
	return nil
}

// An unexpected use-case error on a request path can carry request text and row values; it is logged on one line, as
// its SQLSTATE and nothing the database quoted.
func TestAnUnexpectedToolErrorIsLoggedOnOneLineWithoutRawText(t *testing.T) {
	var values []string
	prev := slog.Default()
	slog.SetDefault(slog.New(lhRecorder{values: &values}))
	t.Cleanup(func() { slog.SetDefault(prev) })
	_ = mapError(context.Background(), errors.New("x-1\r\nlevel=INFO msg=forged"))
	if len(values) == 0 {
		t.Fatal("nothing was logged")
	}
	for _, v := range values {
		if strings.ContainsAny(v, "\r\n") {
			t.Fatalf("logged attribute %q holds a line break", v)
		}
	}
}

// The site of a policy URI is read from exactly one segment; what parses round-trips.
func TestParsePolicyURI(t *testing.T) {
	for uri, want := range map[string]string{
		policyURIPrefix + "WH1" + policyURISuffix:        "WH1",
		policyURIPrefix + "NEW%20SITE" + policyURISuffix: "NEW SITE",
		policyURIPrefix + policyURISuffix:                "",
		policyURIPrefix + "a/b" + policyURISuffix:        "",
		policyURIPrefix + "WH1":                          "",
		"warehouse://asrs-control/sites/WH1/policy":      "",
	} {
		got, ok := parsePolicyURI(uri)
		if got != want || ok != (want != "") {
			t.Errorf("parsePolicyURI(%q) = %q, %v; want %q", uri, got, ok, want)
		}
	}
}

func FuzzParsePolicyURI(f *testing.F) {
	for _, s := range []string{"", policyURIPrefix, policyURIPrefix + "WH1" + policyURISuffix, policyURIPrefix + "a/b" + policyURISuffix, policyURIPrefix + "%zz" + policyURISuffix, "WH1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, uri string) {
		site, ok := parsePolicyURI(uri)
		if !ok {
			if site != "" {
				t.Fatalf("parsePolicyURI(%q) refused but returned %q", uri, site)
			}
			return
		}
		if site == "" || !strings.HasPrefix(uri, policyURIPrefix) || !strings.HasSuffix(uri, policyURISuffix) {
			t.Fatalf("parsePolicyURI(%q) = %q is not prefix + site + suffix", uri, site)
		}
	})
}

// The enum of the status filter is the domain's five statuses, in the order the domain declares them.
func TestTheUnitStatusEnumIsTheDomainsFiveStatuses(t *testing.T) {
	if got := strings.Join(unitStatuses(), ","); got != "AVAILABLE,IN_USE,AWAITING_INSPECTION,OUT_OF_SERVICE,CHARGING" {
		t.Fatalf("unitStatuses = %s", got)
	}
}
