package equipment_test

import (
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func TestRegisterUnitStatusFollowsTheTypeAndTheGate(t *testing.T) {
	truck, aid := mustType(t, truckDef()), mustType(t, aidDef())
	for _, c := range []struct {
		name string
		ty   *equipment.Type
		gate bool
		want equipment.Status
	}{
		{"requires a check, gate on", truck, true, equipment.StatusAwaitingInspection},
		{"requires a check, gate off", truck, false, equipment.StatusAvailable},
		{"no check, gate on", aid, true, equipment.StatusAvailable},
		{"no check, gate off", aid, false, equipment.StatusAvailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := mustUnit(t, c.ty, c.gate)
			if u.Status() != c.want || u.Version() != 1 || u.ID() != unitID || u.Site() != site || u.Code() != "RT-01" || u.TypeCode() != c.ty.Code() {
				t.Fatalf("unit = %s %s %s %s %s v%d", u.ID(), u.Site(), u.Code(), u.TypeCode(), u.Status(), u.Version())
			}
			noOutOfServiceNoPass(t, u)
			e := onlyEvent[equipment.UnitRegistered](t, u.PullEvents())
			want := equipment.UnitRegistered{UnitID: unitID, Site: site, UnitCode: "RT-01", TypeCode: c.ty.Code(), Status: c.want, Version: 1, OccurredAt: t0}
			if e != want || e.EventName() != "UnitRegistered" {
				t.Fatalf("event = %+v, want %+v", e, want)
			}
		})
	}
}

func noOutOfServiceNoPass(t *testing.T, u *equipment.Unit) {
	t.Helper()
	if _, ok := u.OutOfService(); ok {
		t.Fatal("the unit is out of service")
	}
	if _, ok := u.LastPassAt(); ok {
		t.Fatal("the unit has a pass")
	}
}

func TestRegisterUnitRefusesBadArguments(t *testing.T) {
	ty := mustType(t, aidDef())
	cases := []struct {
		name string
		id   shared.UnitID
		site shared.SiteCode
		code shared.UnitCode
		ty   *equipment.Type
		want error
	}{
		{"bad id", "nope", site, "RT-01", ty, shared.ErrInvalidUnitID},
		{"bad site", unitID, " WH1", "RT-01", ty, shared.ErrInvalidSiteCode},
		{"bad code", unitID, site, "-RT", ty, shared.ErrInvalidUnitCode},
		{"no type", unitID, site, "RT-01", nil, equipment.ErrInvalidType},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u, err := equipment.RegisterUnit(t0, c.id, c.site, c.code, c.ty, false)
			isErr(t, c.name, err, c.want)
			if u != nil {
				t.Fatal("a refused registration returned a unit")
			}
		})
	}
}

func TestTakeOutOfServiceFromEveryStatusThatAllowsIt(t *testing.T) {
	for _, from := range []equipment.Status{equipment.StatusAvailable, equipment.StatusAwaitingInspection, equipment.StatusCharging} {
		for _, reason := range []equipment.OutOfServiceReason{equipment.ReasonRepair, equipment.ReasonDamage, equipment.ReasonMaintenance, equipment.ReasonOther} {
			checkTakeOutOfService(t, from, reason)
		}
	}
}

func checkTakeOutOfService(t *testing.T, from equipment.Status, reason equipment.OutOfServiceReason) {
	t.Helper()
	u := unitIn(t, from)
	u.PullEvents()
	now := t0.Add(2 * time.Hour)
	if err := u.TakeOutOfService(now, reason); err != nil {
		t.Fatalf("%s -> OUT_OF_SERVICE for %s: %v", from, reason, err)
	}
	oos, ok := u.OutOfService()
	if u.Status() != equipment.StatusOutOfService || !ok || oos.Reason != reason || !oos.Since.Equal(now) || u.Version() != 4 {
		t.Fatalf("unit = %s %+v %v v%d", u.Status(), oos, ok, u.Version())
	}
	if _, ok := u.LastPassAt(); ok {
		t.Fatal("going out of service must clear the last pass")
	}
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	want := equipment.AvailabilityChanged{UnitID: unitID, Site: site, UnitCode: "RT-01", TypeCode: "reach-truck", Status: equipment.StatusOutOfService,
		PreviousStatus: from, Reason: reason, Version: 4, OccurredAt: now}
	if e != want || e.EventName() != "AvailabilityChanged" {
		t.Fatalf("event = %+v, want %+v", e, want)
	}
}

func TestTakeOutOfServiceRefusals(t *testing.T) {
	for _, bad := range []equipment.OutOfServiceReason{equipment.ReasonFailedInspection, equipment.ReasonDefectReported, "BOGUS", "", "repair"} {
		u := unitIn(t, equipment.StatusAvailable)
		isErr(t, "reason "+string(bad), u.TakeOutOfService(t0, bad), equipment.ErrInvalidReason)
		if u.Status() != equipment.StatusAvailable || u.Version() != 3 {
			t.Fatalf("a refused command changed the unit: %s v%d", u.Status(), u.Version())
		}
	}
	oos := unitIn(t, equipment.StatusOutOfService)
	err := oos.TakeOutOfService(t0, equipment.ReasonDamage)
	isErr(t, "already out of service", err, equipment.ErrAlreadyOutOfService)
	isErr(t, "already out of service is also an illegal transition", err, equipment.ErrIllegalTransition)
	if r, _ := oos.OutOfService(); r.Reason != equipment.ReasonRepair || oos.Version() != 3 {
		t.Fatalf("a refused command changed the unit: %+v v%d", r, oos.Version())
	}
	// An invalid reason is reported before the state is looked at.
	isErr(t, "bad reason on a unit out of service", oos.TakeOutOfService(t0, "BOGUS"), equipment.ErrInvalidReason)
}

func TestReturnToService(t *testing.T) {
	truck, aid := mustType(t, truckDef()), mustType(t, aidDef())
	for _, c := range []struct {
		name string
		ty   *equipment.Type
		gate bool
		want equipment.Status
	}{
		{"requires a check, gate on", truck, true, equipment.StatusAwaitingInspection},
		{"requires a check, gate off", truck, false, equipment.StatusAvailable},
		{"no check", aid, true, equipment.StatusAvailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := mustUnit(t, c.ty, false)
			if err := u.TakeOutOfService(t0, equipment.ReasonDamage); err != nil {
				t.Fatal(err)
			}
			u.PullEvents()
			now := t0.Add(time.Hour)
			if err := u.ReturnToService(now, c.ty, c.gate); err != nil {
				t.Fatal(err)
			}
			if _, ok := u.OutOfService(); u.Status() != c.want || ok || u.Version() != 3 {
				t.Fatalf("unit = %s v%d, out of service %v", u.Status(), u.Version(), ok)
			}
			if _, ok := u.LastPassAt(); ok {
				t.Fatal("returning to service must leave no pass")
			}
			e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
			if e.Status != c.want || e.PreviousStatus != equipment.StatusOutOfService || e.Reason != "" || e.Version != 3 || !e.OccurredAt.Equal(now) {
				t.Fatalf("event = %+v", e)
			}
		})
	}
}

func TestReturnToServiceRefusals(t *testing.T) {
	truck := mustType(t, truckDef())
	for _, from := range []equipment.Status{equipment.StatusAvailable, equipment.StatusAwaitingInspection, equipment.StatusInUse, equipment.StatusCharging} {
		u := unitIn(t, from)
		err := u.ReturnToService(t0, truck, true)
		isErr(t, "return from "+string(from), err, equipment.ErrNotOutOfService)
		isErr(t, "return from "+string(from), err, equipment.ErrIllegalTransition)
		if u.Status() != from || u.Version() != 3 || u.PullEvents() != nil {
			t.Fatalf("a refused command changed the unit")
		}
	}
	oos := unitIn(t, equipment.StatusOutOfService)
	isErr(t, "no type", oos.ReturnToService(t0, nil, false), equipment.ErrInvalidType)
	isErr(t, "other type", oos.ReturnToService(t0, mustType(t, aidDef()), false), equipment.ErrTypeMismatch)
	if oos.Status() != equipment.StatusOutOfService || oos.Version() != 3 {
		t.Fatal("a refused command changed the unit")
	}
}

func TestChargingCycle(t *testing.T) {
	u := mustUnit(t, mustType(t, aidDef()), false)
	u.PullEvents()
	if err := u.StartCharging(t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	if u.Status() != equipment.StatusCharging || u.Version() != 2 || e.Status != equipment.StatusCharging || e.PreviousStatus != equipment.StatusAvailable || e.Version != 2 || e.Reason != "" {
		t.Fatalf("after StartCharging: %s v%d %+v", u.Status(), u.Version(), e)
	}
	if err := u.EndCharging(t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	e = onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	if u.Status() != equipment.StatusAvailable || u.Version() != 3 || e.Status != equipment.StatusAvailable || e.PreviousStatus != equipment.StatusCharging || e.Version != 3 {
		t.Fatalf("after EndCharging: %s v%d %+v", u.Status(), u.Version(), e)
	}
}

func TestChargingRefusals(t *testing.T) {
	for _, from := range []equipment.Status{equipment.StatusAwaitingInspection, equipment.StatusInUse, equipment.StatusOutOfService, equipment.StatusCharging} {
		u := unitIn(t, from)
		isErr(t, "StartCharging from "+string(from), u.StartCharging(t0), equipment.ErrIllegalTransition)
		if u.Status() != from || u.Version() != 3 || u.PullEvents() != nil {
			t.Fatalf("a refused StartCharging changed the unit from %s", from)
		}
	}
	for _, from := range []equipment.Status{equipment.StatusAvailable, equipment.StatusAwaitingInspection, equipment.StatusInUse, equipment.StatusOutOfService} {
		u := unitIn(t, from)
		isErr(t, "EndCharging from "+string(from), u.EndCharging(t0), equipment.ErrIllegalTransition)
		if u.Status() != from || u.Version() != 3 || u.PullEvents() != nil {
			t.Fatalf("a refused EndCharging changed the unit from %s", from)
		}
	}
}

func TestEnumsAreClosed(t *testing.T) {
	for c, want := range map[equipment.Class]bool{equipment.ClassPoweredTruck: true, equipment.ClassMobileAid: true, equipment.ClassDevice: true, "": false, "powered_truck": false, "FORKLIFT": false} {
		if c.Valid() != want {
			t.Errorf("class %q Valid = %v, want %v", c, c.Valid(), want)
		}
	}
	for s, want := range map[equipment.Status]bool{equipment.StatusAvailable: true, equipment.StatusInUse: true, equipment.StatusAwaitingInspection: true,
		equipment.StatusOutOfService: true, equipment.StatusCharging: true, "": false, "available": false, "BROKEN": false} {
		if s.Valid() != want {
			t.Errorf("status %q Valid = %v, want %v", s, s.Valid(), want)
		}
	}
}

func TestReasonsAreClosedAndOnlyFourAreCommandable(t *testing.T) {
	// reason -> commandable; every key is Valid.
	valid := map[equipment.OutOfServiceReason]bool{
		equipment.ReasonFailedInspection: false, equipment.ReasonDefectReported: false,
		equipment.ReasonRepair: true, equipment.ReasonDamage: true, equipment.ReasonMaintenance: true, equipment.ReasonOther: true,
	}
	for r, commandable := range valid {
		if !r.Valid() || r.Commandable() != commandable {
			t.Errorf("reason %s: Valid %v, Commandable %v, want true, %v", r, r.Valid(), r.Commandable(), commandable)
		}
	}
	for _, r := range []equipment.OutOfServiceReason{"", "CLEANING", "INSPECTION", "repair"} {
		if r.Valid() || r.Commandable() {
			t.Errorf("reason %q is Valid or Commandable", r)
		}
	}
}

func TestWireSpellings(t *testing.T) {
	for got, want := range map[string]string{
		string(equipment.StatusAvailable): "AVAILABLE", string(equipment.StatusInUse): "IN_USE", string(equipment.StatusAwaitingInspection): "AWAITING_INSPECTION",
		string(equipment.StatusOutOfService): "OUT_OF_SERVICE", string(equipment.StatusCharging): "CHARGING",
		string(equipment.ClassPoweredTruck): "POWERED_TRUCK", string(equipment.ClassMobileAid): "MOBILE_AID", string(equipment.ClassDevice): "DEVICE",
		string(equipment.ReasonFailedInspection): "FAILED_INSPECTION", string(equipment.ReasonDefectReported): "DEFECT_REPORTED", string(equipment.ReasonRepair): "REPAIR",
		string(equipment.ReasonDamage): "DAMAGE", string(equipment.ReasonMaintenance): "MAINTENANCE", string(equipment.ReasonOther): "OTHER",
	} {
		if got != want {
			t.Errorf("wire spelling %q, want %q", got, want)
		}
	}
}

func TestErrorMessages(t *testing.T) {
	for err, want := range map[error]string{
		equipment.ErrAlreadyOutOfService: "the unit is already out of service",
		equipment.ErrNotOutOfService:     "the unit is not out of service",
		equipment.ErrIllegalTransition:   "the unit's status does not allow that command",
	} {
		if err.Error() != want {
			t.Errorf("message %q, want %q", err.Error(), want)
		}
	}
	if errors.Is(equipment.ErrAlreadyOutOfService, equipment.ErrNotOutOfService) || errors.Is(equipment.ErrIllegalTransition, equipment.ErrNotOutOfService) {
		t.Fatal("the specific refusals must not match each other or be matched by the general one")
	}
}

func TestEventsAreOrderedAndPulledOnce(t *testing.T) {
	u := mustUnit(t, mustType(t, aidDef()), false)
	if err := u.StartCharging(t0); err != nil {
		t.Fatal(err)
	}
	if err := u.EndCharging(t0); err != nil {
		t.Fatal(err)
	}
	events := u.PullEvents()
	if len(events) != 3 || events[0].EventName() != "UnitRegistered" || events[1].EventName() != "AvailabilityChanged" || events[2].EventName() != "AvailabilityChanged" {
		t.Fatalf("events = %v", events)
	}
	for i, want := range []shared.Version{1, 2, 3} {
		var got shared.Version
		switch e := events[i].(type) {
		case equipment.UnitRegistered:
			got = e.Version
		case equipment.AvailabilityChanged:
			got = e.Version
		}
		if got != want {
			t.Errorf("event %d version = %d, want %d", i, got, want)
		}
	}
	if u.PullEvents() != nil {
		t.Fatal("a second PullEvents returned events")
	}
}

func TestTakeOutOfServiceWhileInUse(t *testing.T) {
	now := t0.Add(2 * time.Hour)
	u := unitIn(t, equipment.StatusInUse)
	if err := u.TakeOutOfService(now, equipment.ReasonRepair); err != nil {
		t.Fatal(err)
	}
	oos, in := u.OutOfService()
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	if !in || oos.Reason != equipment.ReasonRepair || !oos.Since.Equal(now) || u.Version() != 4 || e.PreviousStatus != equipment.StatusInUse || e.Status != equipment.StatusOutOfService || e.Reason != equipment.ReasonRepair {
		t.Fatalf("after TakeOutOfService from IN_USE: %+v %v v%d %+v", oos, in, u.Version(), e)
	}
	if _, has := u.LastPassAt(); has {
		t.Fatal("a unit that went out of service from IN_USE kept its pass")
	}
}

func TestSignOnAndSignOff(t *testing.T) {
	for _, c := range []struct {
		name     string
		from     equipment.Status
		gate     bool
		wantPass bool
	}{{"available, gate on", equipment.StatusAvailable, true, true}, {"available, gate off", equipment.StatusAvailable, false, true}, {"awaiting, gate off", equipment.StatusAwaitingInspection, false, false}} {
		t.Run(c.name, func(t *testing.T) {
			u := unitIn(t, c.from)
			signOnAndCheck(t, u, c.from, c.gate)
			signOffAndCheck(t, u)
			if _, has := u.LastPassAt(); has != c.wantPass {
				t.Fatalf("pass held after sign-on and sign-off = %v, want %v", has, c.wantPass)
			}
		})
	}
}

func signOnAndCheck(t *testing.T, u *equipment.Unit, from equipment.Status, gate bool) {
	t.Helper()
	now := t0.Add(time.Hour)
	if err := u.SignOn(now, gate); err != nil {
		t.Fatal(err)
	}
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	if u.Status() != equipment.StatusInUse || u.Version() != 4 || e.Status != equipment.StatusInUse || e.PreviousStatus != from || e.Version != 4 || e.Reason != "" || !e.OccurredAt.Equal(now) {
		t.Fatalf("after SignOn: %s v%d %+v", u.Status(), u.Version(), e)
	}
}

func signOffAndCheck(t *testing.T, u *equipment.Unit) {
	t.Helper()
	if err := u.SignOff(t0.Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	if u.Status() != equipment.StatusAvailable || u.Version() != 5 || e.Status != equipment.StatusAvailable || e.PreviousStatus != equipment.StatusInUse || e.Version != 5 {
		t.Fatalf("after SignOff: %s v%d %+v", u.Status(), u.Version(), e)
	}
}

func TestSignOnRefusals(t *testing.T) {
	for _, c := range []struct {
		from equipment.Status
		gate bool
	}{{equipment.StatusAwaitingInspection, true}, {equipment.StatusInUse, false}, {equipment.StatusOutOfService, false}, {equipment.StatusCharging, false}} {
		u := unitIn(t, c.from)
		isErr(t, "SignOn from "+string(c.from), u.SignOn(t0, c.gate), equipment.ErrIllegalTransition)
		if u.Status() != c.from || u.Version() != 3 || u.PullEvents() != nil {
			t.Fatalf("a refused SignOn changed the unit from %s", c.from)
		}
	}
}

func TestSignOffRefusals(t *testing.T) {
	for _, from := range []equipment.Status{equipment.StatusAvailable, equipment.StatusAwaitingInspection, equipment.StatusOutOfService, equipment.StatusCharging} {
		u := unitIn(t, from)
		isErr(t, "SignOff from "+string(from), u.SignOff(t0), equipment.ErrIllegalTransition)
		isErr(t, "ReportDefect from "+string(from), u.ReportDefect(t0), equipment.ErrIllegalTransition)
		if u.Status() != from || u.Version() != 3 || u.PullEvents() != nil {
			t.Fatalf("a refused command changed the unit from %s", from)
		}
	}
}

func TestReportDefect(t *testing.T) {
	now := t0.Add(3 * time.Hour)
	u := unitIn(t, equipment.StatusInUse)
	if err := u.ReportDefect(now); err != nil {
		t.Fatal(err)
	}
	oos, in := u.OutOfService()
	e := onlyEvent[equipment.AvailabilityChanged](t, u.PullEvents())
	if !in || oos.Reason != equipment.ReasonDefectReported || !oos.Since.Equal(now) || u.Version() != 4 || e.Reason != equipment.ReasonDefectReported || e.PreviousStatus != equipment.StatusInUse {
		t.Fatalf("after ReportDefect: %+v %v v%d %+v", oos, in, u.Version(), e)
	}
	if _, has := u.LastPassAt(); has {
		t.Fatal("a unit with a reported defect kept its pass")
	}
}
