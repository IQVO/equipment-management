package shared_test

import (
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Every fuzz target holds the same contract: never panic; an accepted input satisfies Valid, and
// parsing the accepted value again returns it unchanged.

func FuzzNewSiteCode(f *testing.F) {
	for _, s := range []string{"WH1", " WH1 ", "", "a\x00", "\xff", "armaz\u00e9m"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewSiteCode(s)
		if err != nil {
			return
		}
		if !v.Valid() {
			t.Fatalf("NewSiteCode(%q) = %q, not Valid", s, v)
		}
		if again, err := shared.NewSiteCode(v.String()); err != nil || again != v {
			t.Fatalf("NewSiteCode is not idempotent on %q", v)
		}
	})
}

func FuzzNewAssociateID(f *testing.F) {
	for _, s := range []string{"a-1", " a-1 ", "", "a\x1b", "\xff", "Ana"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewAssociateID(s)
		if err != nil {
			return
		}
		if !v.Valid() {
			t.Fatalf("NewAssociateID(%q) = %q, not Valid", s, v)
		}
		if again, err := shared.NewAssociateID(v.String()); err != nil || again != v {
			t.Fatalf("NewAssociateID is not idempotent on %q", v)
		}
	})
}

func FuzzNewStationID(f *testing.F) {
	for _, s := range []string{"PACK-04", " PACK-04 ", "", "a\x00", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewStationID(s)
		if err != nil {
			return
		}
		if !v.Valid() {
			t.Fatalf("NewStationID(%q) = %q, not Valid", s, v)
		}
		if again, err := shared.NewStationID(v.String()); err != nil || again != v {
			t.Fatalf("NewStationID is not idempotent on %q", v)
		}
	})
}

func FuzzNewQualificationName(f *testing.F) {
	for _, s := range []string{"reach-truck", " Reach Truck ", "", "a\x00", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewQualificationName(s)
		if err != nil {
			return
		}
		if !v.Valid() {
			t.Fatalf("NewQualificationName(%q) = %q, not Valid", s, v)
		}
	})
}

func FuzzNewUnitCode(f *testing.F) {
	for _, s := range []string{"RT-01", "a", "", "-a", "a b", "A" + "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewUnitCode(s)
		if err != nil {
			return
		}
		if v.String() != s || !v.Valid() {
			t.Fatalf("NewUnitCode(%q) = %q", s, v)
		}
	})
}

func FuzzNewTypeCode(f *testing.F) {
	for _, s := range []string{"reach-truck", "a", "", "A", "-a", "a_b", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewTypeCode(s)
		if err != nil {
			return
		}
		if v.String() != s || !v.Valid() || !shared.EquipCapability(v).Valid() {
			t.Fatalf("NewTypeCode(%q) = %q", s, v)
		}
	})
}

func FuzzNewTemplateID(f *testing.F) {
	for _, s := range []string{"pre-use", "a", "", "A", "-a", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewTemplateID(s)
		if err != nil {
			return
		}
		if v.String() != s || !v.Valid() {
			t.Fatalf("NewTemplateID(%q) = %q", s, v)
		}
	})
}

func FuzzNewCapability(f *testing.F) {
	for _, s := range []string{"access:LIFT_LOW", "access:LIFT_HIGH", "access:lift-high", "access:A_", "hu:pallet", "hu:PALLET", "equip:reach-truck", "", "access:", "skill:pick", "access:A", "access:a\n", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := shared.NewCapability(s)
		if err != nil {
			if reCapability.MatchString(s) {
				t.Fatalf("NewCapability(%q) refused what the grammar accepts: %v", s, err)
			}
			return
		}
		if v.String() != s || !v.Valid() || v.Namespace()+":"+v.Name() != s || !reCapability.MatchString(s) {
			t.Fatalf("NewCapability(%q) = %q", s, v)
		}
	})
}

func FuzzNewIDs(f *testing.F) {
	for _, s := range []string{validUUID, "", "0194F3C2-7B1A-7C3E-8A5D-1234567890AB", "0194f3c2-7b1a-4c3e-8a5d-1234567890ab", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		u, errU := shared.NewUnitID(s)
		se, errS := shared.NewSessionID(s)
		i, errI := shared.NewInspectionID(s)
		if (errU == nil) != (errS == nil) || (errS == nil) != (errI == nil) {
			t.Fatalf("the id parsers disagree on %q: %v %v %v", s, errU, errS, errI)
		}
		if errU == nil && (u.String() != s || se.String() != s || i.String() != s || !u.Valid() || !se.Valid() || !i.Valid()) {
			t.Fatalf("an accepted id changed or is not Valid: %q", s)
		}
	})
}
