package inspection

import (
	"fmt"
	"slices"
)

// Evaluate turns a template and the answers to it into a result. It is a pure function of its arguments.
//
// Every answer must be a code, every required item must be answered, every answered item must be listed in the
// template and NOT_APPLICABLE only goes where the item allows it. The result is FAIL when a required item is
// answered DEFECT and PASS otherwise; an optional item answered DEFECT is returned as advisory and never fails.
// failed and advisory are sorted by code and are nil when empty.
//
// When the request is wrong in several ways, the first of these refusals applies: ErrInvalidAnswer,
// ErrRequiredItemUnanswered, ErrUnknownItem, ErrNotApplicableNotAllowed. The error names the offending item: the
// first unanswered required item in the template's order, otherwise the lowest code of that kind.
func Evaluate(t *Template, answers map[ItemCode]Answer) (result Result, failed, advisory []ItemCode, err error) {
	if t == nil {
		return "", nil, nil, fmt.Errorf("%w: no template", ErrInvalidTemplate)
	}
	codes := sortedCodes(answers)
	if err := checkAnswers(t, answers, codes); err != nil {
		return "", nil, nil, err
	}
	for _, code := range codes {
		if answers[code] != AnswerDefect {
			continue
		}
		if item, _ := t.Item(code); item.Required {
			failed = append(failed, code)
		} else {
			advisory = append(advisory, code)
		}
	}
	if len(failed) > 0 {
		return ResultFail, failed, advisory, nil
	}
	return ResultPass, nil, advisory, nil
}

func sortedCodes(answers map[ItemCode]Answer) []ItemCode {
	codes := make([]ItemCode, 0, len(answers))
	for code := range answers {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}

// checkAnswers returns the first refusal that applies, in the documented order.
func checkAnswers(t *Template, answers map[ItemCode]Answer, codes []ItemCode) error {
	for _, code := range codes {
		if !answers[code].Valid() {
			return fmt.Errorf("%w: %s", ErrInvalidAnswer, code)
		}
	}
	for _, item := range t.def.Items {
		if _, answered := answers[item.Code]; item.Required && !answered {
			return fmt.Errorf("%w: %s", ErrRequiredItemUnanswered, item.Code)
		}
	}
	for _, code := range codes {
		if _, listed := t.Item(code); !listed {
			return fmt.Errorf("%w: %s", ErrUnknownItem, code)
		}
	}
	for _, code := range codes {
		if item, _ := t.Item(code); answers[code] == AnswerNotApplicable && !item.AllowNotApplicable {
			return fmt.Errorf("%w: %s", ErrNotApplicableNotAllowed, code)
		}
	}
	return nil
}
