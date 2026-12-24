package session_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// A change of the licence copy ends a session in progress only when the site checks licences, the unit's type names
// this very qualification and the copy no longer says the associate may use it.
func TestLicenceEndsASession(t *testing.T) {
	ty, other := truck(t), aid(t)
	on, off := policyWith(t, settingsOf(true, false)), policyWith(t, settingsOf(false, false))
	grant := func(from time.Time, until time.Time) *licence.Standing {
		return standing(t, licence.Granted{Associate: ana, Qualification: reachQ, ValidFrom: from, ValidUntil: until, Version: 1})
	}
	revoked := standing(t, licence.Revoked{Associate: ana, Qualification: reachQ, At: t0, Version: 1})
	elsewhere := standing(t, licence.Granted{Associate: ana, Qualification: "forklift", ValidFrom: t0.Add(-hour), Version: 1})
	for _, c := range []struct {
		name   string
		policy bool
		typ    bool
		st     *licence.Standing
		want   session.Reason
	}{
		{"valid", true, true, grant(t0.Add(-hour), time.Time{}), ""},
		{"valid until later", true, true, grant(t0.Add(-hour), t0.Add(hour)), ""},
		{"revoked", true, true, revoked, session.ReasonLicenceRevoked},
		{"no row at all", true, true, nil, session.ReasonLicenceRevoked},
		{"expired", true, true, grant(t0.Add(-2*hour), t0.Add(-hour)), session.ReasonLicenceExpired},
		{"expired exactly now", true, true, grant(t0.Add(-2*hour), t0), session.ReasonLicenceExpired},
		{"not yet valid", true, true, grant(t0.Add(hour), time.Time{}), session.ReasonLicenceRevoked},
		{"the site does not check licences", false, true, revoked, ""},
		{"the type names no licence", true, false, revoked, ""},
		{"a licence for another qualification", true, true, elsewhere, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, typ := off, other
			if c.policy {
				p = on
			}
			if c.typ {
				typ = ty
			}
			got, ends := session.LicenceEnds(t0, typ, p, c.st)
			if got != c.want || ends != (c.want != "") {
				t.Fatalf("LicenceEnds = %q, %v; want %q", got, ends, c.want)
			}
		})
	}
}

// LicenceEnds against the plain rule written again: the verdict of the copy at the instant, mapped to a reason.
func TestPropLicenceEndsAgainstThePlainRule(t *testing.T) {
	ty := truck(t)
	rapid.Check(t, func(t *rapid.T) {
		check := rapid.Bool().Draw(t, "check")
		p := policyWith(t, settingsOf(check, false))
		offset := func(name string) time.Duration {
			return time.Duration(rapid.IntRange(-3, 3).Draw(t, name)) * hour
		}
		from := t0.Add(offset("from"))
		until := from.Add(time.Duration(rapid.IntRange(1, 5).Draw(t, "length")) * hour)
		var ev licence.Event = licence.Granted{Associate: ana, Qualification: reachQ, ValidFrom: from, Version: 1}
		var wantReason session.Reason
		switch rapid.IntRange(0, 4).Draw(t, "kind") {
		case 0:
			ev, wantReason = licence.Revoked{Associate: ana, Qualification: reachQ, At: t0, Version: 1}, session.ReasonLicenceRevoked
		case 1:
			ev = licence.Granted{Associate: ana, Qualification: reachQ, ValidFrom: from, ValidUntil: until, Version: 1}
			if !until.After(t0) {
				wantReason = session.ReasonLicenceExpired
			}
		}
		if _, isGrant := ev.(licence.Granted); isGrant && from.After(t0) {
			wantReason = session.ReasonLicenceRevoked
		}
		var st *licence.Standing
		if rapid.IntRange(0, 5).Draw(t, "row") == 0 {
			wantReason = session.ReasonLicenceRevoked
		} else {
			s, _, err := licence.Apply(nil, ev)
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}
			st = &s
		}
		if !check {
			wantReason = ""
		}
		got, ends := session.LicenceEnds(t0, ty, p, st)
		if got != wantReason || ends != (wantReason != "") {
			t.Fatalf("LicenceEnds = %q, %v; plain rule says %q (check %v, row %v)", got, ends, wantReason, check, st != nil)
		}
	})
}
