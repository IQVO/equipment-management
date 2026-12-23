package inspection_test

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

// fataler is what the helpers need of a *testing.T and of a *rapid.T alike.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

const (
	inspectionID = "0194f3c2-7b1a-7c3e-8a5d-1234567890cd"
	unitID       = "0194f3c2-7b1a-7c3e-8a5d-1234567890ab"
	site         = "WH1"
	associate    = "assoc-17"
)

var t0 = time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)

// checklist is a valid definition with the four kinds of item: required without N/A, required with N/A, optional
// with N/A and optional without N/A.
func checklist() inspection.TemplateDefinition {
	return inspection.TemplateDefinition{
		ID: "pre-use-reach", Version: 2, Title: "Reach truck pre-use check",
		Items: []inspection.Item{
			{Code: "brakes", Text: "Service brake holds on a slope", Required: true},
			{Code: "horn", Text: "Horn sounds", Required: true, AllowNotApplicable: true},
			{Code: "lights", Text: "Work lights work", AllowNotApplicable: true},
			{Code: "mirror", Text: "Mirror is clean"},
		},
	}
}

func mustTemplate(t fataler, def inspection.TemplateDefinition) *inspection.Template {
	t.Helper()
	tpl, err := inspection.Publish(t0, def, def.Version > 1)
	if err != nil {
		t.Fatalf("Publish(%+v): %v", def, err)
	}
	return tpl
}

// answersOf builds an answer set from code, answer pairs.
func answersOf(pairs ...string) map[inspection.ItemCode]inspection.Answer {
	m := map[inspection.ItemCode]inspection.Answer{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[inspection.ItemCode(pairs[i])] = inspection.Answer(pairs[i+1])
	}
	return m
}

// allOK answers every required item of the checklist.
func allOK() map[inspection.ItemCode]inspection.Answer {
	return answersOf("brakes", "OK", "horn", "OK")
}

func submission(tpl *inspection.Template, answers map[inspection.ItemCode]inspection.Answer) inspection.Submission {
	return inspection.Submission{
		ID: inspectionID, UnitID: unitID, Site: site, Template: tpl, Associate: associate, Answers: answers, At: t0,
	}
}

func mustSubmit(t fataler, tpl *inspection.Template, answers map[inspection.ItemCode]inspection.Answer) *inspection.PreUseInspection {
	t.Helper()
	in, err := inspection.Submit(submission(tpl, answers))
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return in
}

func unitAfter(status equipment.Status) inspection.UnitAfter {
	return inspection.UnitAfter{Code: "RT-01", TypeCode: "reach-truck", Status: status, Version: 4}
}
