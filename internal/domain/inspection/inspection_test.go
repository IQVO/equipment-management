package inspection_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
)

func TestSubmitAPassingInspection(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	in := mustSubmit(t, tpl, answersOf("brakes", "OK", "horn", "NOT_APPLICABLE", "mirror", "DEFECT"))
	if in.ID() != inspectionID || in.UnitID() != unitID || in.Site() != site || in.Associate() != associate || !in.RecordedAt().Equal(t0) {
		t.Fatalf("inspection = %+v", in.Snapshot())
	}
	if in.TemplateID() != "pre-use-reach" || in.TemplateVersion() != 2 || in.Result() != inspection.ResultPass {
		t.Fatalf("template %s v%d result %s", in.TemplateID(), in.TemplateVersion(), in.Result())
	}
	if len(in.FailedItemCodes()) != 0 || !reflect.DeepEqual(in.AdvisoryItemCodes(), []inspection.ItemCode{"mirror"}) {
		t.Fatalf("failed %v advisory %v", in.FailedItemCodes(), in.AdvisoryItemCodes())
	}
	if !reflect.DeepEqual(in.Answers(), answersOf("brakes", "OK", "horn", "NOT_APPLICABLE", "mirror", "DEFECT")) {
		t.Fatalf("answers = %v", in.Answers())
	}
}

func TestSubmitAFailingInspectionIsARecordNotAnError(t *testing.T) {
	in := mustSubmit(t, mustTemplate(t, checklist()), answersOf("brakes", "DEFECT", "horn", "DEFECT"))
	if in.Result() != inspection.ResultFail || !reflect.DeepEqual(in.FailedItemCodes(), []inspection.ItemCode{"brakes", "horn"}) || len(in.AdvisoryItemCodes()) != 0 {
		t.Fatalf("result %s failed %v advisory %v", in.Result(), in.FailedItemCodes(), in.AdvisoryItemCodes())
	}
}

func TestSubmitRefusals(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	cases := map[string]struct {
		mutate func(*inspection.Submission)
		want   error
	}{
		"bad inspection id":   {func(s *inspection.Submission) { s.ID = "x" }, inspection.ErrInvalidInspection},
		"bad unit id":         {func(s *inspection.Submission) { s.UnitID = "x" }, inspection.ErrInvalidInspection},
		"bad site":            {func(s *inspection.Submission) { s.Site = "" }, inspection.ErrInvalidInspection},
		"untrimmed site":      {func(s *inspection.Submission) { s.Site = " WH1" }, inspection.ErrInvalidInspection},
		"blank associate":     {func(s *inspection.Submission) { s.Associate = "" }, inspection.ErrInvalidInspection},
		"untrimmed associate": {func(s *inspection.Submission) { s.Associate = "a " }, inspection.ErrInvalidInspection},
		"no template":         {func(s *inspection.Submission) { s.Template = nil }, inspection.ErrInvalidTemplate},
		"no time":             {func(s *inspection.Submission) { s.At = time.Time{} }, inspection.ErrInvalidInspection},
		"unanswered":          {func(s *inspection.Submission) { s.Answers = nil }, inspection.ErrRequiredItemUnanswered},
		"unknown item":        {func(s *inspection.Submission) { s.Answers = answersOf("brakes", "OK", "horn", "OK", "x", "OK") }, inspection.ErrUnknownItem},
		"N/A not allowed":     {func(s *inspection.Submission) { s.Answers = answersOf("brakes", "NOT_APPLICABLE", "horn", "OK") }, inspection.ErrNotApplicableNotAllowed},
		"invalid answer":      {func(s *inspection.Submission) { s.Answers = answersOf("brakes", "fine", "horn", "OK") }, inspection.ErrInvalidAnswer},
	}
	for name, c := range cases {
		s := submission(tpl, allOK())
		c.mutate(&s)
		in, err := inspection.Submit(s)
		if !errors.Is(err, c.want) || in != nil {
			t.Errorf("%s: got %v, %v; want %v and no inspection", name, in, err, c.want)
		}
	}
}

func TestSubmitNamesTheIdentityThatIsWrong(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	s := submission(tpl, allOK())
	s.Associate = ""
	if _, err := inspection.Submit(s); !errors.Is(err, inspection.ErrInvalidInspection) || !strings.Contains(err.Error(), "associate") {
		t.Errorf("associate: %v", err)
	}
	s = submission(tpl, allOK())
	s.UnitID = "x"
	if _, err := inspection.Submit(s); !errors.Is(err, inspection.ErrInvalidInspection) || !strings.Contains(err.Error(), "unit id") {
		t.Errorf("unit id: %v", err)
	}
}

func TestAnInspectionIsImmutable(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	answers := answersOf("brakes", "DEFECT", "horn", "OK", "mirror", "DEFECT")
	in := mustSubmit(t, tpl, answers)
	answers["brakes"] = "OK" // the caller's map is not shared
	in.Answers()["horn"] = "DEFECT"
	in.FailedItemCodes()[0] = "changed"
	in.AdvisoryItemCodes()[0] = "changed"
	snap := in.Snapshot()
	snap.Answers["horn"] = "DEFECT"
	snap.FailedItemCodes[0] = "changed"
	if in.Result() != inspection.ResultFail || in.Answers()["brakes"] != "DEFECT" || in.Answers()["horn"] != "OK" ||
		in.FailedItemCodes()[0] != "brakes" || in.AdvisoryItemCodes()[0] != "mirror" {
		t.Fatalf("an inspection changed after it was submitted: %+v", in.Snapshot())
	}
}

func TestSubmitRecordsTheInstantInUTC(t *testing.T) {
	s := submission(mustTemplate(t, checklist()), allOK())
	s.At = t0.In(time.FixedZone("x", -3*3600))
	in, err := inspection.Submit(s)
	if err != nil || in.RecordedAt().Location() != time.UTC || !in.RecordedAt().Equal(t0) {
		t.Fatalf("RecordedAt = %v, %v", in.RecordedAt(), err)
	}
}

// TestSnapshotHoldsCodesOnly pins contracts rule 7: the stored record has no free text, no note and no photo. The
// field set is listed, so adding a field is a decision made here on purpose.
func TestSnapshotHoldsCodesOnly(t *testing.T) {
	typ := reflect.TypeOf(inspection.InspectionSnapshot{})
	var got []string
	for i := range typ.NumField() {
		got = append(got, typ.Field(i).Name)
	}
	want := []string{"ID", "UnitID", "Site", "TemplateID", "TemplateVersion", "Associate", "Answers", "Result", "FailedItemCodes", "AdvisoryItemCodes", "RecordedAt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot fields = %v, want %v", got, want)
	}
	if f, _ := typ.FieldByName("Answers"); f.Type.Elem().Kind() != reflect.String {
		t.Fatal("answers are not strings of codes")
	}
	for _, name := range []string{"Note", "Notes", "Comment", "Photo", "Photos", "Evidence", "EvidenceRefs", "Text"} {
		if _, ok := typ.FieldByName(name); ok {
			t.Errorf("the snapshot has a %s field: an inspection holds answer codes only", name)
		}
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	tpl := mustTemplate(t, checklist())
	for _, answers := range []map[inspection.ItemCode]inspection.Answer{
		allOK(),
		answersOf("brakes", "DEFECT", "horn", "OK", "mirror", "DEFECT"),
		answersOf("brakes", "OK", "horn", "NOT_APPLICABLE", "lights", "DEFECT"),
	} {
		in := mustSubmit(t, tpl, answers)
		snap := in.Snapshot()
		back, err := inspection.RestoreInspection(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("restore = %+v, %v; want %+v", back, err, snap)
		}
	}
}

func TestSnapshotOfAPassCarriesNoFailedItems(t *testing.T) {
	snap := mustSubmit(t, mustTemplate(t, checklist()), allOK()).Snapshot()
	if snap.Result != "PASS" || snap.FailedItemCodes != nil || snap.AdvisoryItemCodes != nil || snap.TemplateVersion != 2 || snap.Associate != associate {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestRestoreInspectionRefusesABrokenRecord(t *testing.T) {
	failing := mustSubmit(t, mustTemplate(t, checklist()), answersOf("brakes", "DEFECT", "horn", "OK", "mirror", "DEFECT")).Snapshot()
	cases := map[string]func(*inspection.InspectionSnapshot){
		"bad id":                 func(s *inspection.InspectionSnapshot) { s.ID = "x" },
		"bad unit id":            func(s *inspection.InspectionSnapshot) { s.UnitID = "x" },
		"bad site":               func(s *inspection.InspectionSnapshot) { s.Site = "" },
		"bad template id":        func(s *inspection.InspectionSnapshot) { s.TemplateID = "X" },
		"template version zero":  func(s *inspection.InspectionSnapshot) { s.TemplateVersion = 0 },
		"bad associate":          func(s *inspection.InspectionSnapshot) { s.Associate = "" },
		"no answers":             func(s *inspection.InspectionSnapshot) { s.Answers = nil },
		"bad item code":          func(s *inspection.InspectionSnapshot) { s.Answers = map[string]string{"X": "OK"} },
		"bad answer":             func(s *inspection.InspectionSnapshot) { s.Answers["horn"] = "ok" },
		"bad result":             func(s *inspection.InspectionSnapshot) { s.Result = "pass" },
		"fail with no failed":    func(s *inspection.InspectionSnapshot) { s.FailedItemCodes = nil },
		"pass with failed":       func(s *inspection.InspectionSnapshot) { s.Result = "PASS" },
		"failed item not DEFECT": func(s *inspection.InspectionSnapshot) { s.FailedItemCodes = []string{"horn"} },
		"failed item unanswered": func(s *inspection.InspectionSnapshot) { s.FailedItemCodes = []string{"wheels"} },
		"failed not sorted": func(s *inspection.InspectionSnapshot) {
			s.FailedItemCodes = []string{"mirror", "brakes"}
			s.AdvisoryItemCodes = nil
		},
		"failed twice":             func(s *inspection.InspectionSnapshot) { s.FailedItemCodes = []string{"brakes", "brakes"} },
		"advisory not DEFECT":      func(s *inspection.InspectionSnapshot) { s.AdvisoryItemCodes = []string{"horn"} },
		"advisory twice":           func(s *inspection.InspectionSnapshot) { s.AdvisoryItemCodes = []string{"mirror", "mirror"} },
		"advisory also failed":     func(s *inspection.InspectionSnapshot) { s.AdvisoryItemCodes = []string{"brakes"} },
		"a DEFECT in neither list": func(s *inspection.InspectionSnapshot) { s.AdvisoryItemCodes = nil },
		"no time":                  func(s *inspection.InspectionSnapshot) { s.RecordedAt = time.Time{} },
	}
	for name, mutate := range cases {
		snap := failing
		snap.Answers = map[string]string{}
		for k, v := range failing.Answers {
			snap.Answers[k] = v
		}
		snap.FailedItemCodes = append([]string(nil), failing.FailedItemCodes...)
		snap.AdvisoryItemCodes = append([]string(nil), failing.AdvisoryItemCodes...)
		mutate(&snap)
		if _, err := inspection.RestoreInspection(snap); !errors.Is(err, inspection.ErrInvalidSnapshot) {
			t.Errorf("%s: err = %v, want ErrInvalidSnapshot", name, err)
		}
	}
}

func TestRecordedEventAfterAPass(t *testing.T) {
	in := mustSubmit(t, mustTemplate(t, checklist()), allOK())
	ev, err := in.Recorded(unitAfter(equipment.StatusAvailable), 8)
	if err != nil {
		t.Fatal(err)
	}
	want := inspection.PreUseInspectionRecorded{
		InspectionID: inspectionID, UnitID: unitID, Site: site, UnitCode: "RT-01", TypeCode: "reach-truck",
		TemplateID: "pre-use-reach", TemplateVersion: 2, Associate: associate, Result: inspection.ResultPass,
		RecordedAt: t0, ValidUntil: t0.Add(8 * time.Hour), UnitStatus: equipment.StatusAvailable, Version: 4,
	}
	if !reflect.DeepEqual(ev, want) || ev.EventName() != "PreUseInspectionRecorded" {
		t.Fatalf("event = %+v\nwant    %+v", ev, want)
	}
}

func TestRecordedEventAfterAFail(t *testing.T) {
	in := mustSubmit(t, mustTemplate(t, checklist()), answersOf("brakes", "DEFECT", "horn", "DEFECT"))
	ev, err := in.Recorded(unitAfter(equipment.StatusOutOfService), 8)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Result != inspection.ResultFail || !reflect.DeepEqual(ev.FailedItemCodes, []inspection.ItemCode{"brakes", "horn"}) ||
		!ev.ValidUntil.IsZero() || ev.UnitStatus != equipment.StatusOutOfService || ev.Version != 4 {
		t.Fatalf("event = %+v", ev)
	}
	ev.FailedItemCodes[0] = "changed"
	if in.FailedItemCodes()[0] != "brakes" {
		t.Fatal("the event shares its failed items with the inspection")
	}
}

func TestRecordedEventRefusesAUnitStateThePassOrFailCannotLeave(t *testing.T) {
	pass := mustSubmit(t, mustTemplate(t, checklist()), allOK())
	fail := mustSubmit(t, mustTemplate(t, checklist()), answersOf("brakes", "DEFECT", "horn", "OK"))
	for _, st := range []equipment.Status{equipment.StatusInUse, equipment.StatusAwaitingInspection, equipment.StatusOutOfService, equipment.StatusCharging, "BOGUS", ""} {
		if _, err := pass.Recorded(unitAfter(st), 8); !errors.Is(err, inspection.ErrInvalidUnitState) {
			t.Errorf("a PASS with the unit %q after: err = %v, want ErrInvalidUnitState", st, err)
		}
	}
	for _, st := range []equipment.Status{equipment.StatusAvailable, equipment.StatusInUse, equipment.StatusAwaitingInspection, equipment.StatusCharging, "BOGUS", ""} {
		if _, err := fail.Recorded(unitAfter(st), 8); !errors.Is(err, inspection.ErrInvalidUnitState) {
			t.Errorf("a FAIL with the unit %q after: err = %v, want ErrInvalidUnitState", st, err)
		}
	}
	bad := map[string]func(*inspection.UnitAfter){
		"bad unit code": func(u *inspection.UnitAfter) { u.Code = "-x" },
		"bad type code": func(u *inspection.UnitAfter) { u.TypeCode = "X" },
		"version zero":  func(u *inspection.UnitAfter) { u.Version = 0 },
	}
	for name, mutate := range bad {
		after := unitAfter(equipment.StatusAvailable)
		mutate(&after)
		if _, err := pass.Recorded(after, 8); !errors.Is(err, inspection.ErrInvalidUnitState) {
			t.Errorf("%s: err = %v, want ErrInvalidUnitState", name, err)
		}
	}
	for _, h := range []int{0, 25, -1} {
		if _, err := pass.Recorded(unitAfter(equipment.StatusAvailable), h); !errors.Is(err, inspection.ErrInvalidValidity) {
			t.Errorf("%d hours: err = %v, want ErrInvalidValidity", h, err)
		}
	}
}

// TestSmallestVersionsAreAccepted: unit version 1 and template version 1 are inclusive lower bounds.
func TestSmallestVersionsAreAccepted(t *testing.T) {
	def := checklist()
	def.Version = 1
	in := mustSubmit(t, mustTemplate(t, def), allOK())
	if in.TemplateVersion() != 1 {
		t.Fatalf("template version = %d", in.TemplateVersion())
	}
	if _, err := inspection.RestoreInspection(in.Snapshot()); err != nil {
		t.Fatalf("an inspection of template version 1 does not restore: %v", err)
	}
	after := unitAfter(equipment.StatusAvailable)
	after.Version = 1
	if ev, err := in.Recorded(after, 8); err != nil || ev.Version != 1 {
		t.Fatalf("Recorded with unit version 1 = %+v, %v", ev, err)
	}
}
