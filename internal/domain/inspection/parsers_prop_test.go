package inspection_test

import (
	"regexp"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

var reItemCode = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// noise draws strings that are mostly near misses: the alphabet holds every character class the rules tell apart.
func noise(t *rapid.T, label string) string {
	return rapid.StringOf(rapid.SampledFrom([]rune("aZ09-_. \n\u00e9OKDEFCTNPASLIB/"))).Draw(t, label)
}

func TestPropItemCodeParserAgreesWithItsRegexp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := noise(t, "input")
		c, err := inspection.NewItemCode(s)
		if (err == nil) != reItemCode.MatchString(s) {
			t.Fatalf("NewItemCode(%q) error %v disagrees with the regexp", s, err)
		}
		if err == nil && (c.String() != s || !c.Valid()) {
			t.Fatalf("NewItemCode(%q) = %q: not returned unchanged or not Valid", s, c)
		}
		if inspection.ItemCode(s).Valid() != reItemCode.MatchString(s) {
			t.Fatalf("ItemCode(%q).Valid() disagrees with the regexp", s)
		}
	})
}

func TestPropItemCodesGeneratedFromTheRuleAreAccepted(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`[a-z0-9][a-z0-9-]{0,39}`).Draw(t, "code")
		if c, err := inspection.NewItemCode(s); err != nil || c.String() != s {
			t.Fatalf("NewItemCode(%q) = %q, %v; want it accepted", s, c, err)
		}
	})
}

func TestPropAnswerParserAcceptsExactlyTheThreeCodes(t *testing.T) {
	codes := map[string]bool{"OK": true, "DEFECT": true, "NOT_APPLICABLE": true}
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(noise2(), rapid.SampledFrom([]string{"OK", "DEFECT", "NOT_APPLICABLE", "ok", "Defect", "OK ", " OK", "NOT-APPLICABLE"})).Draw(t, "input")
		a, err := inspection.ParseAnswer(s)
		if (err == nil) != codes[s] {
			t.Fatalf("ParseAnswer(%q) error %v, want accepted = %v", s, err, codes[s])
		}
		if err == nil && (string(a) != s || !a.Valid()) {
			t.Fatalf("ParseAnswer(%q) = %q: not returned unchanged or not Valid", s, a)
		}
		if inspection.Answer(s).Valid() != codes[s] {
			t.Fatalf("Answer(%q).Valid() disagrees with the closed set", s)
		}
	})
}

func noise2() *rapid.Generator[string] {
	return rapid.StringOf(rapid.SampledFrom([]rune("OKDEFCTNPASLIB_ ok\n")))
}
