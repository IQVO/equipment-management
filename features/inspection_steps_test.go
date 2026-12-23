package features_test

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// inspectionRefusals maps the name a scenario uses to the error the domain returns.
var inspectionRefusals = map[string]error{
	"template-version-immutable": inspection.ErrTemplateVersionImmutable,
	"template-version-gap":       inspection.ErrTemplateVersionGap,
	"required-item-unanswered":   inspection.ErrRequiredItemUnanswered,
	"unknown-item":               inspection.ErrUnknownItem,
	"not-applicable-not-allowed": inspection.ErrNotApplicableNotAllowed,
	"invalid-answer":             inspection.ErrInvalidAnswer,
}

// inspectionWorld is the per-scenario state of the inspection scenarios.
type inspectionWorld struct {
	template *inspection.Template
	items    []inspection.Item
	created  bool
	err      error
	record   *inspection.PreUseInspection
	lastPass *time.Time
	hours    int
}

func newInspectionWorld() *inspectionWorld {
	return &inspectionWorld{hours: inspection.DefaultValidityHours}
}

func (w *inspectionWorld) publish(id string, version int, previous bool, items []inspection.Item) error {
	tpl, err := inspection.Publish(time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC), inspection.TemplateDefinition{
		ID: shared.TemplateID(id), Version: version, Title: "Pre-use check", Items: items,
	}, previous)
	if err != nil {
		w.err = err
		return nil
	}
	w.created, w.err = tpl.Reconcile(w.template)
	if w.err == nil && w.created {
		w.template = tpl
	}
	return nil
}

func yesNo(s string) bool { return s == "yes" }

func (w *inspectionWorld) givenChecklist(id string, version int, table *godog.Table) error {
	for _, row := range table.Rows[1:] {
		w.items = append(w.items, inspection.Item{
			Code: inspection.ItemCode(row.Cells[0].Value), Text: "Check " + row.Cells[0].Value,
			Required: yesNo(row.Cells[1].Value), AllowNotApplicable: yesNo(row.Cells[2].Value),
		})
	}
	if err := w.publish(id, version, version > 1, w.items); err != nil || w.err != nil {
		return fmt.Errorf("the background checklist was not published: %v %v", err, w.err)
	}
	return nil
}

// parseAnswers reads `"brakes" OK and "horn" DEFECT` or `"brakes" "text"`: pairs of a quoted code and an answer.
func parseAnswers(spec string) map[inspection.ItemCode]inspection.Answer {
	out := map[inspection.ItemCode]inspection.Answer{}
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' }) {
		for _, piece := range strings.Split(part, " and ") {
			piece = strings.TrimSpace(piece)
			end := strings.Index(piece[1:], "\"") + 1
			code, answer := piece[1:end], strings.Trim(strings.TrimSpace(piece[end+1:]), "\"")
			out[inspection.ItemCode(code)] = inspection.Answer(answer)
		}
	}
	return out
}

func (w *inspectionWorld) submit(spec string) error {
	rec, err := inspection.Submit(inspection.Submission{
		ID: "0194f3c2-7b1a-7c3e-8a5d-1234567890cd", UnitID: "0194f3c2-7b1a-7c3e-8a5d-1234567890ab", Site: "WH1",
		Template: w.template, Associate: "assoc-17", Answers: parseAnswers(spec), At: time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC),
	})
	w.record, w.err = rec, err
	return nil
}

func (w *inspectionWorld) expectRefusal(name string) error {
	want, ok := inspectionRefusals[name]
	if !ok {
		return fmt.Errorf("the scenario names an unknown refusal %q", name)
	}
	if !errors.Is(w.err, want) {
		return fmt.Errorf("the command was answered with %v, want %q (%v)", w.err, name, want)
	}
	return nil
}

func (w *inspectionWorld) expectResult(result string) error {
	if w.err != nil || w.record == nil {
		return fmt.Errorf("no inspection was recorded: %v", w.err)
	}
	if string(w.record.Result()) != result {
		return fmt.Errorf("the result is %s, want %s", w.record.Result(), result)
	}
	return nil
}

func codesText(codes []inspection.ItemCode) string {
	var s []string
	for _, c := range codes {
		s = append(s, `"`+c.String()+`"`)
	}
	return strings.Join(s, ", ")
}

func (w *inspectionWorld) recordedEvent(status string, version int) (inspection.PreUseInspectionRecorded, error) {
	if w.record == nil {
		return inspection.PreUseInspectionRecorded{}, fmt.Errorf("no inspection was recorded: %v", w.err)
	}
	return w.record.Recorded(inspection.UnitAfter{Code: "RT-01", TypeCode: "reach-truck", Status: equipment.Status(status), Version: shared.Version(version)}, inspection.DefaultValidityHours)
}

func (w *inspectionWorld) freshAfter(minutes int) bool {
	pass := *w.lastPass
	return inspection.Fresh(w.lastPass, pass.Add(time.Duration(minutes)*time.Minute), w.hours)
}

func (w *inspectionWorld) expectFresh(minutes int, outcome string) error {
	if got := w.freshAfter(minutes); got != (outcome == "fresh") {
		return fmt.Errorf("a sign-on %d minutes after the pass is fresh = %v, want %s", minutes, got, outcome)
	}
	return nil
}

func registerInspectionSteps(sc *godog.ScenarioContext, w *inspectionWorld) {
	sc.Step(`^the checklist "([^"]*)" version (\d+) is published with the items:$`, w.givenChecklist)
	sc.Step(`^I publish the checklist "([^"]*)" version (\d+) again with the same items$`, func(id string, v int) error { return w.publish(id, v, v > 1, w.items) })
	sc.Step(`^I publish the checklist "([^"]*)" version (\d+) again with the item "([^"]*)" required$`, func(id string, v int, code string) error {
		items := append([]inspection.Item(nil), w.items...)
		for i := range items {
			items[i].Required = items[i].Required || items[i].Code.String() == code
		}
		return w.publish(id, v, v > 1, items)
	})
	sc.Step(`^I publish the checklist "([^"]*)" version (\d+) with no earlier version$`, func(id string, v int) error {
		w.template = nil
		return w.publish(id, v, false, w.items)
	})
	sc.Step(`^the publication is a repeat and stores nothing new$`, func() error {
		if w.err != nil || w.created {
			return fmt.Errorf("the publication was created = %v with error %v, want a repeat", w.created, w.err)
		}
		return nil
	})
	sc.Step(`^the publication is refused as "([^"]*)"$`, w.expectRefusal)
	sc.Step(`^I submit an inspection answering (.+)$`, w.submit)
	sc.Step(`^the inspection is refused as "([^"]*)"$`, w.expectRefusal)
	sc.Step(`^the result is "([^"]*)"$`, w.expectResult)
	sc.Step(`^no item failed$`, func() error {
		if len(w.record.FailedItemCodes()) != 0 {
			return fmt.Errorf("failed items: %v", w.record.FailedItemCodes())
		}
		return nil
	})
	sc.Step(`^the failed items are (.+)$`, func(want string) error {
		if got := codesText(w.record.FailedItemCodes()); got != want {
			return fmt.Errorf("failed items are %s, want %s", got, want)
		}
		return nil
	})
	sc.Step(`^the advisory items are (.+)$`, func(want string) error {
		if got := codesText(w.record.AdvisoryItemCodes()); got != want {
			return fmt.Errorf("advisory items are %s, want %s", got, want)
		}
		return nil
	})
	registerInspectionEventSteps(sc, w)
	registerFreshnessSteps(sc, w)
}

func registerInspectionEventSteps(sc *godog.ScenarioContext, w *inspectionWorld) {
	sc.Step(`^the recorded event is for the unit "([^"]*)" at version (\d+) and lists the failed items (.+)$`, func(status string, version int, failed string) error {
		ev, err := w.recordedEvent(status, version)
		if err != nil {
			return err
		}
		if codesText(ev.FailedItemCodes) != failed || ev.Result != inspection.ResultFail || !ev.ValidUntil.IsZero() || ev.UnitStatus != equipment.Status(status) || int(ev.Version) != version {
			return fmt.Errorf("event = %+v", ev)
		}
		return nil
	})
	sc.Step(`^the recorded event is for the unit "([^"]*)" at version (\d+) and is valid for (\d+) hours$`, func(status string, version, hours int) error {
		ev, err := w.recordedEvent(status, version)
		if err != nil {
			return err
		}
		if ev.Result != inspection.ResultPass || ev.FailedItemCodes != nil || !ev.ValidUntil.Equal(ev.RecordedAt.Add(time.Duration(hours)*time.Hour)) || int(ev.Version) != version {
			return fmt.Errorf("event = %+v", ev)
		}
		return nil
	})
}

func registerFreshnessSteps(sc *godog.ScenarioContext, w *inspectionWorld) {
	pass := time.Date(2026, 12, 22, 6, 30, 0, 0, time.UTC)
	sc.Step(`^a unit passed an inspection and its site allows (\d+) hours$`, func(hours int) error {
		w.lastPass, w.hours = &pass, hours
		return nil
	})
	sc.Step(`^a unit passed an inspection and its site sets no window$`, func() error {
		w.lastPass, w.hours = &pass, inspection.DefaultValidityHours
		return nil
	})
	sc.Step(`^a unit that never passed an inspection$`, func() error {
		w.lastPass = nil
		return nil
	})
	sc.Step(`^a sign-on (\d+) minutes after the pass is (fresh|stale)$`, func(minutes int, outcome string) error { return w.expectFresh(minutes, outcome) })
	sc.Step(`^a sign-on is stale$`, func() error {
		if inspection.Fresh(w.lastPass, time.Date(2026, 12, 22, 7, 0, 0, 0, time.UTC), w.hours) {
			return fmt.Errorf("a unit that never passed is fresh")
		}
		return nil
	})
}
