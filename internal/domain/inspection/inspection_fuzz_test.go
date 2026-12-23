package inspection_test

import (
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

// FuzzNewItemCode: never panic; an accepted code is returned unchanged and Valid.
func FuzzNewItemCode(f *testing.F) {
	for _, s := range []string{"brakes", "a", "", "-a", "A", "a\x00", "\xff", "mast-chains", "\u00e9"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := inspection.NewItemCode(s)
		if err != nil {
			return
		}
		if c.String() != s || !c.Valid() {
			t.Fatalf("NewItemCode(%q) = %q: not returned unchanged or not Valid", s, c)
		}
	})
}

// FuzzParseAnswer: never panic; an accepted answer is one of the three codes, unchanged.
func FuzzParseAnswer(f *testing.F) {
	for _, s := range []string{"OK", "DEFECT", "NOT_APPLICABLE", "ok", "", " OK", "\xff", "FAIL"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a, err := inspection.ParseAnswer(s)
		if err != nil {
			return
		}
		if string(a) != s || (s != "OK" && s != "DEFECT" && s != "NOT_APPLICABLE") {
			t.Fatalf("ParseAnswer(%q) = %q", s, a)
		}
	})
}

// FuzzEvaluate feeds arbitrary answers for the fixed checklist: never panic; a result is PASS or FAIL and the
// failed items are required items answered DEFECT, sorted; an error leaves no result.
func FuzzEvaluate(f *testing.F) {
	f.Add("brakes", "OK", "horn", "DEFECT", "lights", "NOT_APPLICABLE")
	f.Add("", "", "x", "y", "brakes", "FAIL")
	f.Add("mirror", "DEFECT", "brakes", "DEFECT", "horn", "NOT_APPLICABLE")
	tpl := mustTemplate(f, checklist())
	f.Fuzz(func(t *testing.T, c1, a1, c2, a2, c3, a3 string) {
		answers := answersOf(c1, a1, c2, a2, c3, a3)
		result, failed, advisory, err := inspection.Evaluate(tpl, answers)
		if err != nil {
			if result != "" || failed != nil || advisory != nil {
				t.Fatalf("an error came with a result: %q %v %v", result, failed, advisory)
			}
			return
		}
		if !result.Valid() || (result == inspection.ResultFail) != (len(failed) > 0) {
			t.Fatalf("result %q does not match the failed items %v", result, failed)
		}
		for i, code := range failed {
			if i > 0 && failed[i-1] >= code {
				t.Fatalf("failed items %v are not sorted and unique", failed)
			}
			if item, ok := tpl.Item(code); !ok || !item.Required || answers[code] != inspection.AnswerDefect {
				t.Fatalf("failed item %q is not a required item answered DEFECT", code)
			}
		}
	})
}

// FuzzRestoreInspection feeds a stored inspection: never panic; an accepted snapshot restores to itself.
func FuzzRestoreInspection(f *testing.F) {
	f.Add(inspectionID, unitID, "WH1", "pre-use-reach", 2, "assoc-17", "brakes", "OK", "PASS", "")
	f.Add(inspectionID, unitID, "WH1", "pre-use-reach", 2, "assoc-17", "brakes", "DEFECT", "FAIL", "brakes")
	f.Add("", "", "", "", 0, "", "", "", "", "")
	f.Fuzz(func(t *testing.T, id, unit, siteCode, tpl string, version int, who, code, answer, result, failed string) {
		snap := inspection.InspectionSnapshot{
			ID: id, UnitID: unit, Site: siteCode, TemplateID: tpl, TemplateVersion: version, Associate: who,
			Answers: map[string]string{code: answer}, Result: result, RecordedAt: time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC),
		}
		if failed != "" {
			snap.FailedItemCodes = []string{failed}
		}
		in, err := inspection.RestoreInspection(snap)
		if err != nil {
			return
		}
		again, err := inspection.RestoreInspection(in.Snapshot())
		if err != nil || again.Result() != in.Result() || again.ID() != in.ID() {
			t.Fatalf("an accepted snapshot does not restore to itself: %+v, %v", in.Snapshot(), err)
		}
	})
}
