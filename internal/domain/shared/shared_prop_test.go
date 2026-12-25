package shared_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

var (
	reUnitCode   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)
	reTypeCode   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	reCapability = regexp.MustCompile(`^(access:[A-Z][A-Z_]{0,39}|(hu|equip):[a-z0-9-]{1,40})$`)
	reUUIDv7     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// noiseString draws strings that are mostly near misses of a code: the alphabet holds every
// character class a rule distinguishes, so accepted and refused inputs both occur.
func noiseString(t *rapid.T, label string) string {
	return rapid.StringOf(rapid.SampledFrom([]rune("aZ09-_.: \n\u00e9:acehinqsuptlfoxyr"))).Draw(t, label)
}

func TestPropCodeParsersAgreeWithTheirRegexp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := noiseString(t, "input")
		_, errUnit := shared.NewUnitCode(s)
		if (errUnit == nil) != reUnitCode.MatchString(s) {
			t.Fatalf("NewUnitCode(%q) error %v disagrees with the regexp", s, errUnit)
		}
		_, errType := shared.NewTypeCode(s)
		if (errType == nil) != reTypeCode.MatchString(s) {
			t.Fatalf("NewTypeCode(%q) error %v disagrees with the regexp", s, errType)
		}
		_, errTpl := shared.NewTemplateID(s)
		if (errTpl == nil) != reTypeCode.MatchString(s) {
			t.Fatalf("NewTemplateID(%q) error %v disagrees with the regexp", s, errTpl)
		}
		_, errCap := shared.NewCapability(s)
		if (errCap == nil) != reCapability.MatchString(s) {
			t.Fatalf("NewCapability(%q) error %v disagrees with the regexp", s, errCap)
		}
	})
}

func TestPropCapabilitiesGeneratedFromTheRuleAreAccepted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`(access:[A-Z][A-Z_]{0,39}|(hu|equip):[a-z0-9-]{1,40})`).Draw(t, "capability")
		c, err := shared.NewCapability(s)
		if err != nil || c.String() != s || c.Namespace()+":"+c.Name() != s {
			t.Fatalf("NewCapability(%q) = %q, %v", s, c, err)
		}
		code := rapid.StringMatching(`[a-z0-9][a-z0-9-]{0,39}`).Draw(t, "typeCode")
		tc, err := shared.NewTypeCode(code)
		if err != nil || !shared.EquipCapability(tc).Valid() || shared.EquipCapability(tc).Name() != code {
			t.Fatalf("EquipCapability(%q) = %q, %v", code, shared.EquipCapability(tc), err)
		}
	})
}

func TestPropUnitCodesGeneratedFromTheRuleAreAccepted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._-]{0,31}`).Draw(t, "unitCode")
		c, err := shared.NewUnitCode(s)
		if err != nil || c.String() != s {
			t.Fatalf("NewUnitCode(%q) = %q, %v", s, c, err)
		}
	})
}

// opaqueToken is one opaque-token parser under test, reduced to the strings it accepts.
type opaqueToken struct {
	name   string
	limit  int
	parse  func(string) (string, error)
	valid  func(string) bool
	reject error
}

func opaqueTokens() []opaqueToken {
	return []opaqueToken{
		{"SiteCode", shared.MaxSiteCodeLength, func(s string) (string, error) { v, err := shared.NewSiteCode(s); return v.String(), err },
			func(s string) bool { return shared.SiteCode(s).Valid() }, shared.ErrInvalidSiteCode},
		{"AssociateID", shared.MaxAssociateIDLength, func(s string) (string, error) { v, err := shared.NewAssociateID(s); return v.String(), err },
			func(s string) bool { return shared.AssociateID(s).Valid() }, shared.ErrInvalidAssociateID},
		{"StationID", shared.MaxStationIDLength, func(s string) (string, error) { v, err := shared.NewStationID(s); return v.String(), err },
			func(s string) bool { return shared.StationID(s).Valid() }, shared.ErrInvalidStationID},
		{"QualificationName", shared.MaxQualificationNameLength, func(s string) (string, error) { v, err := shared.NewQualificationName(s); return v.String(), err },
			func(s string) bool { return shared.QualificationName(s).Valid() }, shared.ErrInvalidQualificationName},
	}
}

func (o opaqueToken) check(t *rapid.T, s string) {
	trimmed := strings.TrimSpace(s)
	ok := trimmed != "" && len(trimmed) <= o.limit && utf8.ValidString(trimmed) && !strings.ContainsFunc(trimmed, unicode.IsControl)
	got, err := o.parse(s)
	if (err == nil) != ok {
		t.Fatalf("%s(%q): error %v, oracle accepts = %v", o.name, s, err, ok)
	}
	if !ok {
		if !errors.Is(err, o.reject) || got != "" {
			t.Fatalf("%s(%q) = %q, %v; want %v", o.name, s, got, err, o.reject)
		}
		return
	}
	again, err := o.parse(got)
	if got != trimmed || !o.valid(got) || err != nil || again != got {
		t.Fatalf("%s(%q) = %q (valid %v), again %q, %v; want the trimmed value, idempotent", o.name, s, got, o.valid(got), again, err)
	}
}

func TestPropOpaqueTokensAreTrimmedAndBounded(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(rapid.String(), rapid.StringMatching(`[ \t]{0,3}[a-z0-9 ]{0,90}[ \t]{0,3}`)).Draw(t, "input")
		for _, o := range opaqueTokens() {
			o.check(t, s)
		}
	})
}

func TestPropIDsAgreeWithTheUUIDv7Regexp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		generated := rapid.StringMatching(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-fA-F]{4}-[0-9a-f]{12}`).Draw(t, "uuidShaped")
		for _, s := range []string{generated, noiseString(t, "noise")} {
			want := reUUIDv7.MatchString(s)
			_, e1 := shared.NewUnitID(s)
			_, e2 := shared.NewSessionID(s)
			_, e3 := shared.NewInspectionID(s)
			if (e1 == nil) != want || (e2 == nil) != want || (e3 == nil) != want {
				t.Fatalf("%q: regexp says %v, parsers say %v %v %v", s, want, e1, e2, e3)
			}
		}
		v7 := rapid.StringMatching(`[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`).Draw(t, "v7")
		if id, err := shared.NewUnitID(v7); err != nil || id.String() != v7 {
			t.Fatalf("NewUnitID(%q) = %q, %v", v7, id, err)
		}
	})
}

func TestPropVersionNextIsStrictlyIncreasing(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := shared.Version(rapid.Int64Range(0, 1<<40).Draw(t, "version"))
		if v.Next() != v+1 || v.Next().Next() != v+2 {
			t.Fatalf("Next of %d is %d", v, v.Next())
		}
	})
}
