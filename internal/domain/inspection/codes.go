package inspection

// MaxItemCodeLength is the longest item code, in characters.
const MaxItemCodeLength = 40

// ItemCode is the code of one item of a checklist (for example "brakes"): 1..40 characters of a-z 0-9 -,
// starting with a lower-case letter or digit. It is compared exactly; it is never trimmed or case-folded.
type ItemCode string

// NewItemCode validates an item code.
func NewItemCode(v string) (ItemCode, error) {
	if !validItemCode(v) {
		return "", ErrInvalidItemCode
	}
	return ItemCode(v), nil
}

// String returns the code.
func (c ItemCode) String() string { return string(c) }

// Valid reports whether the code satisfies the item code rule.
func (c ItemCode) Valid() bool { return validItemCode(string(c)) }

func validItemCode(v string) bool {
	if v == "" || len(v) > MaxItemCodeLength {
		return false
	}
	for i := 0; i < len(v); i++ {
		b := v[i]
		alnum := b >= 'a' && b <= 'z' || b >= '0' && b <= '9'
		if !alnum && (i == 0 || b != '-') {
			return false
		}
	}
	return true
}

// Answer is what an inspector answers to one item: a closed set of codes, never text.
type Answer string

const (
	// AnswerOK says the item is as it should be.
	AnswerOK Answer = "OK"
	// AnswerDefect says the item has a defect. On a required item it fails the inspection.
	AnswerDefect Answer = "DEFECT"
	// AnswerNotApplicable says the item does not apply to this unit; only an item that allows it may be so
	// answered.
	AnswerNotApplicable Answer = "NOT_APPLICABLE"
)

// ParseAnswer accepts exactly OK, DEFECT and NOT_APPLICABLE, in upper case, with nothing around them.
func ParseAnswer(v string) (Answer, error) {
	if a := Answer(v); a.Valid() {
		return a, nil
	}
	return "", ErrInvalidAnswer
}

// Valid reports whether the answer is one of the three.
func (a Answer) Valid() bool {
	return a == AnswerOK || a == AnswerDefect || a == AnswerNotApplicable
}

// Result is the outcome of an inspection.
type Result string

const (
	// ResultPass is an inspection with no required item answered DEFECT.
	ResultPass Result = "PASS"
	// ResultFail is an inspection with at least one required item answered DEFECT.
	ResultFail Result = "FAIL"
)

// Valid reports whether the result is PASS or FAIL.
func (r Result) Valid() bool { return r == ResultPass || r == ResultFail }
