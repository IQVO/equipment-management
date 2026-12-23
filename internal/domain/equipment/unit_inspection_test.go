package equipment_test

import (
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

// A pass makes an awaiting unit available (a change of status: version, event) and refreshes the pass of an
// available one (a command, so the version moves, but no change of status and no availability event).
func TestRecordPassFromAwaitingInspection(t *testing.T) {
	now := t0.Add(5 * time.Hour)
	u := unitIn(t, equipment.StatusAwaitingInspection)
	if err := u.RecordPass(now); err != nil {
		t.Fatal(err)
	}
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	pass, has := u.LastPassAt()
	if u.Status() != equipment.StatusAvailable || u.Version() != 4 || !has || !pass.Equal(now) {
		t.Fatalf("after RecordPass: %s v%d pass %v %v", u.Status(), u.Version(), pass, has)
	}
	want := equipment.AvailabilityChanged{UnitID: unitID, Site: site, UnitCode: "RT-01", TypeCode: "reach-truck",
		Status: equipment.StatusAvailable, PreviousStatus: equipment.StatusAwaitingInspection, Version: 4, OccurredAt: now}
	if e != want {
		t.Fatalf("event = %+v, want %+v", e, want)
	}
}

func TestRecordPassOnAnAvailableUnitRefreshesThePassWithoutAnEvent(t *testing.T) {
	now := t0.Add(5 * time.Hour)
	u := unitIn(t, equipment.StatusAvailable)
	if err := u.RecordPass(now); err != nil {
		t.Fatal(err)
	}
	pass, has := u.LastPassAt()
	if u.Status() != equipment.StatusAvailable || u.Version() != 4 || !has || !pass.Equal(now) {
		t.Fatalf("after RecordPass: %s v%d pass %v %v", u.Status(), u.Version(), pass, has)
	}
	if events := u.PullEvents(); events != nil {
		t.Fatalf("a pass that changed no status raised %v", events)
	}
	later := now.Add(time.Hour)
	if err := u.RecordPass(later); err != nil {
		t.Fatal(err)
	}
	if pass, _ := u.LastPassAt(); !pass.Equal(later) || u.Version() != 5 {
		t.Fatalf("the second pass left %v at v%d", pass, u.Version())
	}
}

func TestRecordFailTakesTheUnitOutOfServiceForTheFailedInspection(t *testing.T) {
	now := t0.Add(6 * time.Hour)
	for _, from := range []equipment.Status{equipment.StatusAvailable, equipment.StatusAwaitingInspection} {
		u := unitIn(t, from)
		if err := u.RecordFail(now); err != nil {
			t.Fatalf("RecordFail from %s: %v", from, err)
		}
		oos, in := u.OutOfService()
		e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
		if !in || oos.Reason != equipment.ReasonFailedInspection || !oos.Since.Equal(now) || u.Version() != 4 || u.Status() != equipment.StatusOutOfService {
			t.Fatalf("after RecordFail from %s: %+v %v %s v%d", from, oos, in, u.Status(), u.Version())
		}
		if e.PreviousStatus != from || e.Status != equipment.StatusOutOfService || e.Reason != equipment.ReasonFailedInspection || e.Version != 4 {
			t.Fatalf("event = %+v", e)
		}
		if _, has := u.LastPassAt(); has {
			t.Fatalf("a failed inspection from %s left a pass", from)
		}
	}
}

// Every other status refuses both, changes nothing and raises nothing.
func TestInspectionResultRefusals(t *testing.T) {
	for _, from := range []equipment.Status{equipment.StatusInUse, equipment.StatusOutOfService, equipment.StatusCharging} {
		u := unitIn(t, from)
		before := u.Snapshot()
		isErr(t, "RecordPass from "+string(from), u.RecordPass(t0), equipment.ErrIllegalTransition)
		isErr(t, "RecordFail from "+string(from), u.RecordFail(t0), equipment.ErrIllegalTransition)
		after := u.Snapshot()
		if after.Status != before.Status || after.Version != before.Version || after.LastPassAt != before.LastPassAt && (after.LastPassAt == nil || before.LastPassAt == nil || !after.LastPassAt.Equal(*before.LastPassAt)) || u.PullEvents() != nil {
			t.Fatalf("a refused inspection result changed the unit from %s: %+v -> %+v", from, before, after)
		}
	}
}

// A pass that was refused must not have touched a pass the unit holds.
func TestRefusedPassKeepsTheOldPass(t *testing.T) {
	u := unitIn(t, equipment.StatusInUse)
	old, _ := u.LastPassAt()
	isErr(t, "RecordPass from IN_USE", u.RecordPass(t0.Add(48*time.Hour)), equipment.ErrIllegalTransition)
	if got, has := u.LastPassAt(); !has || !got.Equal(old) {
		t.Fatalf("the pass is %v %v, want %v", got, has, old)
	}
}

// A repair always needs a new pass: a unit that failed and came back has none.
func TestPassIsClearedByAFailAndByAReturn(t *testing.T) {
	ty := mustType(t, truckDef())
	u := mustUnit(t, ty, false)
	if err := u.RecordPass(t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := u.RecordFail(t0.Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := u.ReturnToService(t0.Add(3*time.Hour), ty, false); err != nil {
		t.Fatal(err)
	}
	if _, has := u.LastPassAt(); has {
		t.Fatal("a unit that failed and returned to service kept a pass")
	}
	if u.Status() != equipment.StatusAvailable || u.Version() != 5 {
		t.Fatalf("unit = %s v%d", u.Status(), u.Version())
	}
}
