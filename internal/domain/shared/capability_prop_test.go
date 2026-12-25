package shared_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// ownerAccessClasses are the access classes the vocabulary owner publishes.
var ownerAccessClasses = []string{"FLOOR", "STEP", "LIFT_LOW", "LIFT_HIGH", "VNA"}

func TestEveryAccessClassOfTheVocabularyOwnerIsAccepted(t *testing.T) {
	for _, class := range ownerAccessClasses {
		c, err := shared.NewCapability("access:" + class)
		if err != nil || c.Namespace() != "access" || c.Name() != class {
			t.Errorf("access:%s = %q, %v; want it accepted", class, c, err)
		}
		if _, err := shared.NewCapability("access:" + strings.ToLower(class)); err == nil {
			t.Errorf("access:%s was accepted: access classes are upper case", strings.ToLower(class))
		}
		if _, err := shared.NewCapability("access:" + strings.ReplaceAll(strings.ToLower(class), "_", "-")); err == nil {
			t.Errorf("the slug spelling of access:%s was accepted", class)
		}
	}
}

// capabilityNoise draws a namespace followed by characters from every class the grammar tells apart.
func capabilityNoise(t *rapid.T) string {
	ns := rapid.SampledFrom([]string{"access:", "hu:", "equip:", "Access:", "skill:", ""}).Draw(t, "namespace")
	return ns + rapid.StringOf(rapid.SampledFrom([]rune("aZAL09-_.\u00e9 \n:xyEZ"))).Draw(t, "name")
}

func TestPropCapabilityAgreesWithItsGrammarOnNearMisses(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := capabilityNoise(t)
		c, err := shared.NewCapability(s)
		if (err == nil) != reCapability.MatchString(s) {
			t.Fatalf("NewCapability(%q) error %v disagrees with the grammar", s, err)
		}
		if err == nil && (c.String() != s || !c.Valid()) {
			t.Fatalf("NewCapability(%q) = %q", s, c)
		}
		if err != nil && (c != "" || c.Valid() || !strings.Contains(err.Error(), "A-Z")) {
			t.Fatalf("NewCapability(%q) = %q, %v; want empty, invalid and an error naming the access classes", s, c, err)
		}
	})
}

func TestPropAccessNamesAreUpperCaseAndTheOthersLowerCase(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		class := rapid.StringMatching(`[A-Z][A-Z_]{0,39}`).Draw(t, "class")
		if !shared.Capability("access:" + class).Valid() {
			t.Fatalf("access:%s was refused", class)
		}
		// Changing the case of any letter of an accepted name makes it a different, refused, spelling.
		lowered := strings.ToLower(class)
		if lowered != class && shared.Capability("access:"+lowered).Valid() {
			t.Fatalf("access:%s was accepted", lowered)
		}
		name := rapid.StringMatching(`[a-z0-9-]{1,40}`).Draw(t, "name")
		for _, ns := range []string{"hu:", "equip:"} {
			if !shared.Capability(ns + name).Valid() {
				t.Fatalf("%s%s was refused", ns, name)
			}
			if up := strings.ToUpper(name); up != name && shared.Capability(ns+up).Valid() {
				t.Fatalf("%s%s was accepted", ns, up)
			}
		}
		if shared.Capability("access:"+name).Valid() && strings.ToUpper(name) != name {
			t.Fatalf("access:%s was accepted", name)
		}
	})
}

func TestPropNamespaceAndNameRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringMatching(`(access:[A-Z][A-Z_]{0,39}|(hu|equip):[a-z0-9-]{1,40})`).Draw(t, "capability")
		c := shared.Capability(s)
		if c.Namespace()+":"+c.Name() != s || !c.Valid() {
			t.Fatalf("%q does not round trip through Namespace and Name", s)
		}
	})
}
