package inspection_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

func TestEvaluate(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	cases := []struct {
		name     string
		answers  map[inspection.ItemCode]inspection.Answer
		result   inspection.Result
		failed   []inspection.ItemCode
		advisory []inspection.ItemCode
	}{
		{"every required item OK", allOK(), inspection.ResultPass, nil, nil},
		{"optional items answered OK", answersOf("brakes", "OK", "horn", "OK", "lights", "OK", "mirror", "OK"), inspection.ResultPass, nil, nil},
		{"a required N/A where allowed", answersOf("brakes", "OK", "horn", "NOT_APPLICABLE"), inspection.ResultPass, nil, nil},
		{"an optional N/A where allowed", answersOf("brakes", "OK", "horn", "OK", "lights", "NOT_APPLICABLE"), inspection.ResultPass, nil, nil},
		{"a required DEFECT fails", answersOf("brakes", "DEFECT", "horn", "OK"), inspection.ResultFail, []inspection.ItemCode{"brakes"}, nil},
		{"every required DEFECT is listed sorted", answersOf("horn", "DEFECT", "brakes", "DEFECT"), inspection.ResultFail, []inspection.ItemCode{"brakes", "horn"}, nil},
		{"an optional DEFECT never fails", answersOf("brakes", "OK", "horn", "OK", "mirror", "DEFECT"), inspection.ResultPass, nil, []inspection.ItemCode{"mirror"}},
		{"advisory items are listed sorted", answersOf("brakes", "OK", "horn", "OK", "mirror", "DEFECT", "lights", "DEFECT"), inspection.ResultPass, nil, []inspection.ItemCode{"lights", "mirror"}},
		{"a failure and an advisory together", answersOf("brakes", "DEFECT", "horn", "OK", "mirror", "DEFECT"), inspection.ResultFail, []inspection.ItemCode{"brakes"}, []inspection.ItemCode{"mirror"}},
	}
	for _, c := range cases {
		result, failed, advisory, err := inspection.Evaluate(tpl, c.answers)
		if err != nil || result != c.result || !reflect.DeepEqual(failed, c.failed) || !reflect.DeepEqual(advisory, c.advisory) {
			t.Errorf("%s: got %q %v %v %v, want %q %v %v", c.name, result, failed, advisory, err, c.result, c.failed, c.advisory)
		}
	}
}

func TestEvaluateRefusals(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	cases := []struct {
		name    string
		answers map[inspection.ItemCode]inspection.Answer
		want    error
	}{
		{"no answers", nil, inspection.ErrRequiredItemUnanswered},
		{"an empty answer set", answersOf(), inspection.ErrRequiredItemUnanswered},
		{"one required item missing", answersOf("brakes", "OK", "mirror", "OK"), inspection.ErrRequiredItemUnanswered},
		{"the other required item missing", answersOf("horn", "OK"), inspection.ErrRequiredItemUnanswered},
		{"a key the template does not list", answersOf("brakes", "OK", "horn", "OK", "wheels", "OK"), inspection.ErrUnknownItem},
		{"a key that is not an item code at all", answersOf("brakes", "OK", "horn", "OK", "Not A Code", "OK"), inspection.ErrUnknownItem},
		{"N/A on a required item that does not allow it", answersOf("brakes", "NOT_APPLICABLE", "horn", "OK"), inspection.ErrNotApplicableNotAllowed},
		{"N/A on an optional item that does not allow it", answersOf("brakes", "OK", "horn", "OK", "mirror", "NOT_APPLICABLE"), inspection.ErrNotApplicableNotAllowed},
		{"an answer that is not a code", answersOf("brakes", "OK", "horn", "PASS"), inspection.ErrInvalidAnswer},
		{"an empty answer", answersOf("brakes", "OK", "horn", ""), inspection.ErrInvalidAnswer},
		{"a lower-case answer", answersOf("brakes", "ok", "horn", "OK"), inspection.ErrInvalidAnswer},
	}
	for _, c := range cases {
		result, failed, advisory, err := inspection.Evaluate(tpl, c.answers)
		if !errors.Is(err, c.want) || result != "" || failed != nil || advisory != nil {
			t.Errorf("%s: got %q %v %v %v, want %v and no result", c.name, result, failed, advisory, err, c.want)
		}
	}
	if _, _, _, err := inspection.Evaluate(nil, allOK()); !errors.Is(err, inspection.ErrInvalidTemplate) {
		t.Errorf("a nil template: err = %v", err)
	}
}

// TestEvaluateNamesTheOffendingItem pins which item an error names when several are wrong: the first unanswered
// required item in the template's order, otherwise the lowest code.
func TestEvaluateNamesTheOffendingItem(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	_, _, _, err := inspection.Evaluate(tpl, nil)
	if err == nil || err.Error() != inspection.ErrRequiredItemUnanswered.Error()+": brakes" {
		t.Errorf("unanswered: %v", err)
	}
	_, _, _, err = inspection.Evaluate(tpl, answersOf("brakes", "OK", "horn", "OK", "zeta", "OK", "alpha", "OK"))
	if err == nil || err.Error() != inspection.ErrUnknownItem.Error()+": alpha" {
		t.Errorf("unknown: %v", err)
	}
	_, _, _, err = inspection.Evaluate(tpl, answersOf("brakes", "NOT_APPLICABLE", "horn", "OK", "mirror", "NOT_APPLICABLE"))
	if err == nil || err.Error() != inspection.ErrNotApplicableNotAllowed.Error()+": brakes" {
		t.Errorf("not applicable: %v", err)
	}
	_, _, _, err = inspection.Evaluate(tpl, answersOf("brakes", "x", "horn", "y"))
	if err == nil || err.Error() != inspection.ErrInvalidAnswer.Error()+": brakes" {
		t.Errorf("invalid answer: %v", err)
	}
}

// TestEvaluateOrderOfRefusals pins which refusal wins when the request is wrong in several ways.
func TestEvaluateOrderOfRefusals(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	// invalid answer beats everything
	_, _, _, err := inspection.Evaluate(tpl, answersOf("horn", "?", "wheels", "OK"))
	if !errors.Is(err, inspection.ErrInvalidAnswer) {
		t.Errorf("invalid answer first: %v", err)
	}
	// unanswered beats unknown and N/A-not-allowed
	_, _, _, err = inspection.Evaluate(tpl, answersOf("horn", "OK", "wheels", "OK", "mirror", "NOT_APPLICABLE"))
	if !errors.Is(err, inspection.ErrRequiredItemUnanswered) {
		t.Errorf("unanswered before unknown: %v", err)
	}
	// unknown beats N/A-not-allowed
	_, _, _, err = inspection.Evaluate(tpl, answersOf("brakes", "OK", "horn", "OK", "wheels", "OK", "mirror", "NOT_APPLICABLE"))
	if !errors.Is(err, inspection.ErrUnknownItem) {
		t.Errorf("unknown before not applicable: %v", err)
	}
}

func TestEvaluateDoesNotChangeItsInput(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	answers := answersOf("brakes", "DEFECT", "horn", "OK", "mirror", "DEFECT")
	_, failed, _, err := inspection.Evaluate(tpl, answers)
	if err != nil || len(answers) != 3 {
		t.Fatalf("answers changed: %v, %v", answers, err)
	}
	failed[0] = "changed"
	_, again, _, _ := inspection.Evaluate(tpl, answers)
	if again[0] != "brakes" {
		t.Fatal("two evaluations share a slice")
	}
}
