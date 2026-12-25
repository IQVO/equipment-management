package shared_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

const validUUID = "0194f3c2-7b1a-7c3e-8a5d-1234567890ab"

// tokenCase is one input of an opaque-token parser and whether it must be accepted.
type tokenCase struct {
	name string
	in   string
	want string // the accepted value; "" means the input must be refused
}

func tokenCases(limit int) []tokenCase {
	return []tokenCase{
		{"plain", "WH1", "WH1"},
		{"keeps case", "Wh-1_a.b", "Wh-1_a.b"},
		{"trims surrounding space", "  WH1\t", "WH1"},
		{"inner space is fine", "North Yard", "North Yard"},
		{"non-ascii is fine", "armaz\u00e9m-1", "armaz\u00e9m-1"},
		{"exactly the limit", strings.Repeat("a", limit), strings.Repeat("a", limit)},
		{"one over the limit", strings.Repeat("a", limit+1), ""},
		{"empty", "", ""},
		{"blank", " \t ", ""},
		{"nul", "a\x00b", ""},
		{"newline inside", "a\nb", ""},
		{"escape", "a\x1bb", ""},
		{"delete", "a\x7fb", ""},
		{"invalid utf-8", "a\xffb", ""},
	}
}

func TestNewSiteCode(t *testing.T) {
	for _, c := range tokenCases(shared.MaxSiteCodeLength) {
		t.Run(c.name, func(t *testing.T) {
			got, err := shared.NewSiteCode(c.in)
			if c.want == "" {
				if !errors.Is(err, shared.ErrInvalidSiteCode) || got != "" {
					t.Fatalf("NewSiteCode(%q) = %q, %v; want ErrInvalidSiteCode", c.in, got, err)
				}
				return
			}
			if err != nil || got.String() != c.want || !got.Valid() {
				t.Fatalf("NewSiteCode(%q) = %q, %v; want %q", c.in, got, err, c.want)
			}
		})
	}
}

func TestSiteCodeValidIsStrict(t *testing.T) {
	for in, want := range map[string]bool{"WH1": true, " WH1": false, "WH1 ": false, "": false, "a\x00": false, strings.Repeat("a", 65): false, strings.Repeat("a", 64): true} {
		if got := shared.SiteCode(in).Valid(); got != want {
			t.Errorf("SiteCode(%q).Valid() = %v, want %v", in, got, want)
		}
	}
}

func TestNewAssociateID(t *testing.T) {
	for _, c := range tokenCases(shared.MaxAssociateIDLength) {
		t.Run(c.name, func(t *testing.T) {
			got, err := shared.NewAssociateID(c.in)
			if c.want == "" {
				if !errors.Is(err, shared.ErrInvalidAssociateID) || got != "" {
					t.Fatalf("NewAssociateID(%q) = %q, %v; want ErrInvalidAssociateID", c.in, got, err)
				}
				return
			}
			if err != nil || got.String() != c.want || !got.Valid() {
				t.Fatalf("NewAssociateID(%q) = %q, %v; want %q", c.in, got, err, c.want)
			}
		})
	}
}

func TestAssociateIDValidIsStrict(t *testing.T) {
	for in, want := range map[string]bool{"a-1": true, " a": false, "a ": false, "": false, "a\x01": false, strings.Repeat("a", 65): false, strings.Repeat("a", 64): true} {
		if got := shared.AssociateID(in).Valid(); got != want {
			t.Errorf("AssociateID(%q).Valid() = %v, want %v", in, got, want)
		}
	}
}

func TestNewQualificationName(t *testing.T) {
	for _, c := range tokenCases(shared.MaxQualificationNameLength) {
		t.Run(c.name, func(t *testing.T) {
			got, err := shared.NewQualificationName(c.in)
			if c.want == "" {
				if !errors.Is(err, shared.ErrInvalidQualificationName) || got != "" {
					t.Fatalf("NewQualificationName(%q) = %q, %v; want ErrInvalidQualificationName", c.in, got, err)
				}
				return
			}
			if err != nil || got.String() != c.want || !got.Valid() {
				t.Fatalf("NewQualificationName(%q) = %q, %v; want %q", c.in, got, err, c.want)
			}
		})
	}
	if shared.MaxQualificationNameLength != 80 {
		t.Fatalf("MaxQualificationNameLength = %d, want 80", shared.MaxQualificationNameLength)
	}
}

func TestQualificationNameValidIsStrict(t *testing.T) {
	for in, want := range map[string]bool{"reach-truck": true, " a": false, "a ": false, "": false, "a\x01": false, strings.Repeat("a", 81): false, strings.Repeat("a", 80): true} {
		if got := shared.QualificationName(in).Valid(); got != want {
			t.Errorf("QualificationName(%q).Valid() = %v, want %v", in, got, want)
		}
	}
}

// codeParser is the shape of the three exact-match code parsers.
type codeParser struct {
	name    string
	parse   func(string) (string, error)
	valid   func(string) bool
	errWant error
	good    []string
	bad     []string
}

func codeParsers() []codeParser {
	return []codeParser{
		{
			name:    "UnitCode",
			parse:   func(s string) (string, error) { v, err := shared.NewUnitCode(s); return v.String(), err },
			valid:   func(s string) bool { return shared.UnitCode(s).Valid() },
			errWant: shared.ErrInvalidUnitCode,
			good:    []string{"A", "a", "0", "RT-01", "rt.01_a", "A" + strings.Repeat("b", 31)},
			bad:     []string{"", "-a", ".a", "_a", " a", "a ", "a b", "a/b", "a\n", "A" + strings.Repeat("b", 32), "\u00e9a", "a\xff"},
		},
		{
			name:    "TypeCode",
			parse:   func(s string) (string, error) { v, err := shared.NewTypeCode(s); return v.String(), err },
			valid:   func(s string) bool { return shared.TypeCode(s).Valid() },
			errWant: shared.ErrInvalidTypeCode,
			good:    []string{"a", "0", "reach-truck", "9-9", "a" + strings.Repeat("b", 39)},
			bad:     []string{"", "-a", "A", "Reach", "a_b", "a.b", " a", "a ", "a\n", "a" + strings.Repeat("b", 40), "\u00e9", "a\xff"},
		},
		{
			name:    "TemplateID",
			parse:   func(s string) (string, error) { v, err := shared.NewTemplateID(s); return v.String(), err },
			valid:   func(s string) bool { return shared.TemplateID(s).Valid() },
			errWant: shared.ErrInvalidTemplateID,
			good:    []string{"a", "0", "pre-use-reach", "a" + strings.Repeat("b", 39)},
			bad:     []string{"", "-a", "A", "a_b", " a", "a\n", "a" + strings.Repeat("b", 40), "a\xff"},
		},
		{
			name:    "Capability",
			parse:   func(s string) (string, error) { v, err := shared.NewCapability(s); return v.String(), err },
			valid:   func(s string) bool { return shared.Capability(s).Valid() },
			errWant: shared.ErrInvalidCapability,
			good: []string{"access:FLOOR", "access:STEP", "access:LIFT_LOW", "access:LIFT_HIGH", "access:VNA", "access:A", "access:A_", "access:" + strings.Repeat("A", 40),
				"hu:pallet", "hu:a", "hu:0-9", "hu:-", "equip:reach-truck", "equip:" + strings.Repeat("a", 40)},
			bad: []string{"", "access", "access:", "hu:", "equip:", ":a", "pallet", "skill:pick", "Access:A", "ACCESS:A", "HU:pallet", "Equip:a",
				// access takes upper-case classes only, as the vocabulary owner writes them
				"access:lift-high", "access:lift-low", "access:floor", "access:step", "access:vna", "access:Floor", "access:a", "access:fLOOR", "access:LIFT-HIGH",
				"access:A1", "access:_A", "access:A-B", "access:A.B", "access:A B", "access:" + strings.Repeat("A", 41), "access:-", "access:0-9",
				// hu and equip stay lower case
				"hu:UPPER", "hu:Pallet", "hu:LIFT_HIGH", "hu:a_b", "equip:Reach-Truck", "equip:A", "equip:a_b", "equip:" + strings.Repeat("a", 41), "hu:" + strings.Repeat("a", 41),
				"access :A", " access:A", "access:A ", "access:A\n", "access:A:B", "access::A", "access:A\xff", "access:\u00c9", "hu:a\xff", "hu:\u00e9"},
		},
	}
}

func TestCodeParsers(t *testing.T) {
	for _, p := range codeParsers() {
		t.Run(p.name, func(t *testing.T) {
			for _, in := range p.good {
				got, err := p.parse(in)
				if err != nil || got != in || !p.valid(in) {
					t.Errorf("%s(%q) = %q, %v; want it accepted unchanged", p.name, in, got, err)
				}
			}
			for _, in := range p.bad {
				got, err := p.parse(in)
				if !errors.Is(err, p.errWant) || got != "" || p.valid(in) {
					t.Errorf("%s(%q) = %q, %v; want %v", p.name, in, got, err, p.errWant)
				}
			}
		})
	}
}

func TestCapabilityParts(t *testing.T) {
	c, err := shared.NewCapability("equip:reach-truck")
	if err != nil {
		t.Fatal(err)
	}
	if c.Namespace() != "equip" || c.Name() != "reach-truck" {
		t.Fatalf("Namespace, Name = %q, %q", c.Namespace(), c.Name())
	}
	if got := shared.EquipCapability("reach-truck"); got != c {
		t.Fatalf("EquipCapability(reach-truck) = %q, want %q", got, c)
	}
	if !shared.EquipCapability("reach-truck").Valid() {
		t.Fatal("EquipCapability of a valid type code must be a valid capability")
	}
	for _, c := range [][3]string{{"access", "X", "access:X"}, {"access", "LIFT_HIGH", "access:LIFT_HIGH"}, {"hu", "x", "hu:x"}} {
		x, err := shared.NewCapability(c[2])
		if err != nil || x.Namespace() != c[0] || x.Name() != c[1] {
			t.Fatalf("%s: %q, %v", c[0], x, err)
		}
	}
}

func TestErrorsAreDistinct(t *testing.T) {
	all := []error{shared.ErrInvalidSiteCode, shared.ErrInvalidAssociateID, shared.ErrInvalidStationID, shared.ErrInvalidQualificationName, shared.ErrInvalidUnitCode,
		shared.ErrInvalidTypeCode, shared.ErrInvalidTemplateID, shared.ErrInvalidCapability, shared.ErrInvalidUnitID, shared.ErrInvalidSessionID, shared.ErrInvalidInspectionID}
	for i, a := range all {
		if a.Error() == "" {
			t.Errorf("error %d has an empty message", i)
		}
		for j, b := range all {
			if i != j && (errors.Is(a, b) || a.Error() == b.Error()) {
				t.Errorf("errors %d and %d are not distinct: %v / %v", i, j, a, b)
			}
		}
	}
}

func TestNewStationID(t *testing.T) {
	for _, c := range tokenCases(shared.MaxStationIDLength) {
		t.Run(c.name, func(t *testing.T) {
			got, err := shared.NewStationID(c.in)
			if c.want == "" {
				if !errors.Is(err, shared.ErrInvalidStationID) || got != "" {
					t.Fatalf("NewStationID(%q) = %q, %v; want ErrInvalidStationID", c.in, got, err)
				}
				return
			}
			if err != nil || got.String() != c.want || !got.Valid() {
				t.Fatalf("NewStationID(%q) = %q, %v; want %q", c.in, got, err, c.want)
			}
		})
	}
}

func TestStationIDValidIsStrict(t *testing.T) {
	for in, want := range map[string]bool{"PACK-04": true, " a": false, "a ": false, "": false, "a\x01": false, strings.Repeat("a", 65): false, strings.Repeat("a", 64): true} {
		if got := shared.StationID(in).Valid(); got != want {
			t.Errorf("StationID(%q).Valid() = %v, want %v", in, got, want)
		}
	}
}
