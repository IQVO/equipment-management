package inspection_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

func TestNewItemCode(t *testing.T) {
	good := []string{"a", "0", "brakes", "mast-chains", "a-", "9-9", strings.Repeat("a", 40)}
	for _, s := range good {
		c, err := inspection.NewItemCode(s)
		if err != nil || c.String() != s || !c.Valid() {
			t.Errorf("NewItemCode(%q) = %q, %v; want it accepted unchanged", s, c, err)
		}
	}
	bad := []string{"", "-a", "A", "aB", "a b", " a", "a ", "a_b", "a.b", "a\n", "\u00e9", "\xff", strings.Repeat("a", 41)}
	for _, s := range bad {
		if c, err := inspection.NewItemCode(s); !errors.Is(err, inspection.ErrInvalidItemCode) || c != "" {
			t.Errorf("NewItemCode(%q) = %q, %v; want ErrInvalidItemCode", s, c, err)
		}
		if inspection.ItemCode(s).Valid() {
			t.Errorf("ItemCode(%q).Valid() = true", s)
		}
	}
}

func TestParseAnswer(t *testing.T) {
	for _, a := range []inspection.Answer{inspection.AnswerOK, inspection.AnswerDefect, inspection.AnswerNotApplicable} {
		got, err := inspection.ParseAnswer(string(a))
		if err != nil || got != a || !a.Valid() {
			t.Errorf("ParseAnswer(%q) = %q, %v", a, got, err)
		}
	}
	if inspection.AnswerOK != "OK" || inspection.AnswerDefect != "DEFECT" || inspection.AnswerNotApplicable != "NOT_APPLICABLE" {
		t.Fatal("the answer codes changed: they are a wire contract")
	}
	for _, s := range []string{"", "ok", "Ok", "defect", " OK", "OK ", "PASS", "FAIL", "NOT APPLICABLE", "N/A", "NA", "OK\n", "\xff"} {
		if got, err := inspection.ParseAnswer(s); !errors.Is(err, inspection.ErrInvalidAnswer) || got != "" {
			t.Errorf("ParseAnswer(%q) = %q, %v; want ErrInvalidAnswer", s, got, err)
		}
		if inspection.Answer(s).Valid() {
			t.Errorf("Answer(%q).Valid() = true", s)
		}
	}
}

func TestResultCodes(t *testing.T) {
	if inspection.ResultPass != "PASS" || inspection.ResultFail != "FAIL" {
		t.Fatal("the result codes changed: they are a wire contract")
	}
	for r, want := range map[inspection.Result]bool{inspection.ResultPass: true, inspection.ResultFail: true, "": false, "pass": false, "OK": false} {
		if r.Valid() != want {
			t.Errorf("Result(%q).Valid() = %v, want %v", r, r.Valid(), want)
		}
	}
}
