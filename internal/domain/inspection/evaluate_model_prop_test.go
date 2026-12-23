package inspection_test

import (
	"errors"
	"fmt"
	"sort"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

// The reference below is written from the rules of the design, not from the implementation: it classifies every
// item once, computes the four possible refusals independently and picks the first that applies in the order the
// design lists them (invalid answer, required item unanswered, unknown item, N/A not allowed).

type refOutcome struct {
	err      error
	failed   []string
	advisory []string
}

func referenceEvaluate(items []inspection.Item, answers map[string]string) refOutcome {
	c := classify(items, answers)
	switch {
	case c.invalid.set:
		return refOutcome{err: fmt.Errorf("%w: %s", inspection.ErrInvalidAnswer, c.invalid.key)}
	case c.unanswered.set:
		return refOutcome{err: fmt.Errorf("%w: %s", inspection.ErrRequiredItemUnanswered, c.unanswered.key)}
	case c.unknown.set:
		return refOutcome{err: fmt.Errorf("%w: %s", inspection.ErrUnknownItem, c.unknown.key)}
	case c.notAllowed.set:
		return refOutcome{err: fmt.Errorf("%w: %s", inspection.ErrNotApplicableNotAllowed, c.notAllowed.key)}
	}
	return refOutcome{failed: c.failed, advisory: c.advisory}
}

// classification is what the reference learns about a request: the first offender of each kind of mistake and the
// defects, all found in one pass over the answers in code order.
type classification struct {
	invalid, unknown, notAllowed, unanswered firstKey
	failed, advisory                         []string
}

func classify(items []inspection.Item, answers map[string]string) classification {
	spec := map[string]inspection.Item{}
	for _, it := range items {
		spec[string(it.Code)] = it
	}
	keys := make([]string, 0, len(answers))
	for k := range answers {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var c classification
	for _, k := range keys {
		a := answers[k]
		it, known := spec[k]
		switch {
		case a != "OK" && a != "DEFECT" && a != "NOT_APPLICABLE":
			c.invalid.keep(k)
		case !known:
			c.unknown.keep(k)
		case a == "NOT_APPLICABLE" && !it.AllowNotApplicable:
			c.notAllowed.keep(k)
		case a == "DEFECT" && it.Required:
			c.failed = append(c.failed, k)
		case a == "DEFECT":
			c.advisory = append(c.advisory, k)
		}
	}
	c.unanswered = firstUnanswered(items, answers)
	return c
}

func firstUnanswered(items []inspection.Item, answers map[string]string) firstKey {
	var f firstKey
	for _, it := range items {
		if _, ok := answers[string(it.Code)]; it.Required && !ok {
			f.keep(it.Code.String())
		}
	}
	return f
}

// firstKey remembers the first key offered to it, which may be the empty string.
type firstKey struct {
	key string
	set bool
}

func (f *firstKey) keep(k string) {
	if !f.set {
		f.key, f.set = k, true
	}
}

type evalCoverage struct{ seen map[string]int }

func (c *evalCoverage) note(kind string) { c.seen[kind]++ }

func drawTemplate(t *rapid.T) []inspection.Item {
	n := rapid.IntRange(2, 7).Draw(t, "items")
	items := make([]inspection.Item, n)
	for i := range items {
		items[i] = inspection.Item{
			Code: inspection.ItemCode(fmt.Sprintf("item-%d", i)), Text: "an item",
			Required: rapid.Bool().Draw(t, "required"), AllowNotApplicable: rapid.Bool().Draw(t, "allowNA"),
		}
	}
	return items
}

// drawAnswers draws mostly valid answer sets, with every kind of mistake in the mix at a low rate, so that the
// PASS, FAIL and advisory paths are reached as often as the refusals.
func drawAnswers(t *rapid.T, items []inspection.Item) map[string]string {
	answers := map[string]string{}
	oneIn20 := rapid.IntRange(0, 19)
	pool := rapid.SampledFrom([]string{"OK", "OK", "DEFECT", "DEFECT", "DEFECT", "NOT_APPLICABLE"})
	for _, it := range items {
		if (it.Required && oneIn20.Draw(t, "requiredAbsent") == 0) || (!it.Required && oneIn20.Draw(t, "optionalAbsent") < 6) {
			continue
		}
		a := pool.Draw(t, "answer")
		if a == "NOT_APPLICABLE" && !it.AllowNotApplicable && oneIn20.Draw(t, "keepBadNA") < 4 {
			a = "OK"
		}
		if oneIn20.Draw(t, "badValue") == 0 {
			a = rapid.SampledFrom([]string{"ok", "FAIL", ""}).Draw(t, "badAnswer")
		}
		answers[string(it.Code)] = a
	}
	if oneIn20.Draw(t, "unknownKey") < 2 {
		answers[rapid.SampledFrom([]string{"ghost", "item-9", "Not A Code", ""}).Draw(t, "unknownKeyName")] = rapid.SampledFrom([]string{"OK", "DEFECT"}).Draw(t, "unknownAnswer")
	}
	return answers
}

func runEvaluateModel(t *rapid.T, cov *evalCoverage) {
	items := drawTemplate(t)
	tpl := mustTemplate(t, inspection.TemplateDefinition{ID: "model", Version: 1, Title: "Model", Items: items})
	raw := drawAnswers(t, items)
	typed := map[inspection.ItemCode]inspection.Answer{}
	for k, v := range raw {
		typed[inspection.ItemCode(k)] = inspection.Answer(v)
	}
	want := referenceEvaluate(items, raw)
	result, failed, advisory, err := inspection.Evaluate(tpl, typed)
	if want.err != nil {
		checkRefusal(t, cov, raw, want.err, err)
		if result != "" || failed != nil || advisory != nil {
			t.Fatalf("an error came with a result: %q %v %v", result, failed, advisory)
		}
		return
	}
	if err != nil {
		t.Fatalf("answers %v: unexpected error %v", raw, err)
	}
	wantResult := inspection.ResultPass
	if len(want.failed) > 0 {
		wantResult = inspection.ResultFail
	}
	if result != wantResult || !sameCodes(failed, want.failed) || !sameCodes(advisory, want.advisory) {
		t.Fatalf("answers %v: got %q %v %v, want %q %v %v", raw, result, failed, advisory, wantResult, want.failed, want.advisory)
	}
	cov.note(string(result))
	if len(advisory) > 0 {
		cov.note("advisory")
	}
	if len(failed) > 1 {
		cov.note("several-failed")
	}
}

func checkRefusal(t *rapid.T, cov *evalCoverage, raw map[string]string, want, got error) {
	if got == nil || got.Error() != want.Error() {
		t.Fatalf("answers %v: error %v, want %v", raw, got, want)
	}
	for _, kind := range []error{inspection.ErrInvalidAnswer, inspection.ErrRequiredItemUnanswered, inspection.ErrUnknownItem, inspection.ErrNotApplicableNotAllowed} {
		if errors.Is(got, kind) {
			cov.note(kind.Error())
		}
	}
}

func sameCodes(got []inspection.ItemCode, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if string(got[i]) != want[i] {
			return false
		}
	}
	return true
}

func TestPropEvaluateAgainstAReference(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runEvaluateModel(t, &evalCoverage{seen: map[string]int{}}) })
}

// TestPropEvaluateModelCoverage asserts the generators reach every kind of outcome (test your generators). A round
// is 100 random cases, so a rare kind can be missed by one round; the test runs up to five rounds and fails only if
// a kind is still unreached after all of them.
func TestPropEvaluateModelCoverage(t *testing.T) {
	cov := &evalCoverage{seen: map[string]int{}}
	kinds := []string{"PASS", "FAIL", "advisory", "several-failed",
		inspection.ErrInvalidAnswer.Error(), inspection.ErrRequiredItemUnanswered.Error(), inspection.ErrUnknownItem.Error(), inspection.ErrNotApplicableNotAllowed.Error()}
	missing := func() []string {
		var out []string
		for _, kind := range kinds {
			if cov.seen[kind] == 0 {
				out = append(out, kind)
			}
		}
		return out
	}
	for round := 0; round < 5 && len(missing()) > 0; round++ {
		rapid.Check(t, func(t *rapid.T) { runEvaluateModel(t, cov) })
	}
	if m := missing(); len(m) > 0 {
		t.Errorf("the model test never reached %v: %v", m, cov.seen)
	}
}

// TestPropEvaluateIsIndependentOfMapOrder runs the same answers twice: the outcome must be identical.
func TestPropEvaluateIsIndependentOfMapOrder(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		items := drawTemplate(t)
		tpl := mustTemplate(t, inspection.TemplateDefinition{ID: "model", Version: 1, Title: "Model", Items: items})
		typed := map[inspection.ItemCode]inspection.Answer{}
		for k, v := range drawAnswers(t, items) {
			typed[inspection.ItemCode(k)] = inspection.Answer(v)
		}
		r1, f1, a1, e1 := inspection.Evaluate(tpl, typed)
		for range 5 {
			r2, f2, a2, e2 := inspection.Evaluate(tpl, typed)
			if r1 != r2 || fmt.Sprint(f1, a1, e1) != fmt.Sprint(f2, a2, e2) {
				t.Fatalf("two evaluations of one answer set differ: %v %v %v %v vs %v %v %v %v", r1, f1, a1, e1, r2, f2, a2, e2)
			}
		}
	})
}
