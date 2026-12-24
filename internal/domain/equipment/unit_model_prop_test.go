package equipment_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

// The reference is the transition table of the design, written down once as data. A command that is not
// in the table for the unit's status must be refused with ErrIllegalTransition and leave everything as it was.
const (
	toReturnTarget  equipment.Status = "*return" // the target of a return to service depends on the type and the gate
	toSignOnGateOff equipment.Status = "*signon" // a sign-on from AWAITING_INSPECTION is legal only while the gate is off
)

var transitions = map[equipment.Status]map[string]equipment.Status{
	equipment.StatusAvailable:          {"take": equipment.StatusOutOfService, "start": equipment.StatusCharging, "signon": equipment.StatusInUse, "pass": equipment.StatusAvailable, "fail": equipment.StatusOutOfService},
	equipment.StatusAwaitingInspection: {"take": equipment.StatusOutOfService, "signon": toSignOnGateOff, "pass": equipment.StatusAvailable, "fail": equipment.StatusOutOfService},
	equipment.StatusCharging:           {"take": equipment.StatusOutOfService, "end": equipment.StatusAvailable},
	equipment.StatusOutOfService:       {"return": toReturnTarget},
	equipment.StatusInUse:              {"take": equipment.StatusOutOfService, "signoff": equipment.StatusAvailable, "defect": equipment.StatusOutOfService},
}

var allStatuses = []equipment.Status{equipment.StatusAvailable, equipment.StatusInUse, equipment.StatusAwaitingInspection, equipment.StatusOutOfService, equipment.StatusCharging}

// unitCoverage counts what a run actually exercised ("test your generators").
type unitCoverage struct {
	ran      map[string]int
	statuses map[equipment.Status]int
}

func newUnitCoverage() *unitCoverage {
	return &unitCoverage{ran: map[string]int{}, statuses: map[equipment.Status]int{}}
}

type unitModel struct {
	status   equipment.Status
	version  int64
	hasPass  bool
	requires bool // the unit's type requires a pre-use check
	events   []expectedEvent
}

type expectedEvent struct {
	name    string
	status  equipment.Status
	version int64
}

type unitHarness struct {
	u   *equipment.Unit
	m   *unitModel
	typ *equipment.Type
	cov *unitCoverage
}

func newUnitHarness(t *rapid.T, cov *unitCoverage) *unitHarness {
	truck, aid := mustType(t, truckDef()), mustType(t, aidDef())
	h := &unitHarness{cov: cov, m: &unitModel{}}
	switch start := rapid.SampledFrom([]string{"truck-gate-on", "truck-gate-off", "aid", "restore"}).Draw(t, "start"); start {
	case "truck-gate-on", "truck-gate-off":
		h.typ = truck
		h.u = mustUnit(t, truck, start == "truck-gate-on")
		h.m.requires, h.m.version = true, 1
		h.m.status = equipment.StatusAvailable
		if start == "truck-gate-on" {
			h.m.status = equipment.StatusAwaitingInspection
		}
	case "aid":
		h.typ = aid
		h.u = mustUnit(t, aid, rapid.Bool().Draw(t, "gate"))
		h.m.status, h.m.version = equipment.StatusAvailable, 1
	default:
		h.typ = truck
		h.m.requires = true
		h.m.status = rapid.SampledFrom(allStatuses).Draw(t, "restoredStatus")
		h.u = restoreIn(t, h.m.status, rapid.Bool().Draw(t, "withPass"))
		h.m.version = 3
		h.m.hasPass = h.m.status != equipment.StatusOutOfService && h.m.status != equipment.StatusAwaitingInspection && h.u.Snapshot().LastPassAt != nil
	}
	h.m.events = []expectedEvent{}
	if h.u.Version() == 1 {
		h.m.events = append(h.m.events, expectedEvent{"UnitRegistered", h.m.status, 1})
	}
	return h
}

// restoreIn restores a unit in a status; withPass is honoured where the status may keep a pass.
func restoreIn(t fataler, status equipment.Status, withPass bool) *equipment.Unit {
	snap := unitIn(t, status).Snapshot()
	if !withPass {
		snap.LastPassAt = nil
	}
	u, err := equipment.RestoreUnit(snap)
	if err != nil {
		t.Fatalf("RestoreUnit: %v", err)
	}
	return u
}

func (h *unitHarness) target(action string) (equipment.Status, bool) {
	to, ok := transitions[h.m.status][action]
	return to, ok
}

// legalTarget is target with the one gate-dependent row resolved: a sign-on from AWAITING_INSPECTION is legal only
// while the site's pre-use gate is off.
func (h *unitHarness) legalTarget(action string, gateOn bool) (equipment.Status, bool) {
	to, ok := h.target(action)
	if to == toSignOnGateOff {
		return equipment.StatusInUse, !gateOn
	}
	return to, ok
}

// step checks one command's outcome against the table and records the model's move.
func (h *unitHarness) step(t *rapid.T, action string, err error, to equipment.Status) {
	h.stepWithGate(t, action, err, to, false)
}

func (h *unitHarness) stepWithGate(t *rapid.T, action string, err error, to equipment.Status, gateOn bool) {
	want, legal := h.legalTarget(action, gateOn)
	if !legal {
		h.cov.ran[action+":refused"]++
		isErr(t, fmt.Sprintf("%s from %s", action, h.m.status), err, equipment.ErrIllegalTransition)
		return
	}
	h.cov.ran[action+":ok"]++
	if err != nil {
		t.Fatalf("%s from %s: unexpected error %v", action, h.m.status, err)
	}
	if want != toReturnTarget && want != to {
		t.Fatalf("table error: %s from %s leads to %s, not %s", action, h.m.status, want, to)
	}
	// changed because: a pass on an available unit is a command that changes no status, so it moves the version and
	// raises no availability event; every other command still changes the status and raises one.
	changed := to != h.m.status
	h.m.status = to
	h.m.version++
	h.m.hasPass = h.m.hasPass && (to == equipment.StatusAvailable || to == equipment.StatusCharging || to == equipment.StatusInUse)
	if action == "pass" {
		h.m.hasPass = true
	}
	// A pass on an available unit refreshes the pass and counts as a command, but the status did not change: no
	// availability event ("every change of status", ADR 0002 decision 16).
	if changed {
		h.m.events = append(h.m.events, expectedEvent{"AvailabilityChanged", to, h.m.version})
	}
}

func (h *unitHarness) take(t *rapid.T) {
	reasons := []equipment.OutOfServiceReason{equipment.ReasonRepair, equipment.ReasonDamage, equipment.ReasonMaintenance, equipment.ReasonOther,
		equipment.ReasonFailedInspection, equipment.ReasonDefectReported, "BOGUS", ""}
	reason := rapid.SampledFrom(reasons).Draw(t, "reason")
	err := h.u.TakeOutOfService(t0, reason)
	if !reason.Commandable() {
		h.cov.ran["take:badreason"]++
		isErr(t, "take with reason "+string(reason), err, equipment.ErrInvalidReason)
		return
	}
	h.step(t, "take", err, equipment.StatusOutOfService)
	if err == nil {
		if got, ok := h.u.OutOfService(); !ok || got.Reason != reason {
			t.Fatalf("out of service = %+v %v, want reason %s", got, ok, reason)
		}
	}
}

func (h *unitHarness) start(t *rapid.T) {
	h.step(t, "start", h.u.StartCharging(t0), equipment.StatusCharging)
}

func (h *unitHarness) end(t *rapid.T) {
	h.step(t, "end", h.u.EndCharging(t0), equipment.StatusAvailable)
}

func (h *unitHarness) signOn(t *rapid.T) {
	gate := rapid.Bool().Draw(t, "gate")
	if gate && h.m.status == equipment.StatusAwaitingInspection {
		h.cov.ran["signon:gate"]++
	}
	h.stepWithGate(t, "signon", h.u.SignOn(t0, gate), equipment.StatusInUse, gate)
}

func (h *unitHarness) signOff(t *rapid.T) {
	h.step(t, "signoff", h.u.SignOff(t0), equipment.StatusAvailable)
}

func (h *unitHarness) defect(t *rapid.T) {
	was := h.m.status
	h.step(t, "defect", h.u.ReportDefect(t0), equipment.StatusOutOfService)
	if got, ok := h.u.OutOfService(); was == equipment.StatusInUse && (!ok || got.Reason != equipment.ReasonDefectReported) {
		t.Fatalf("defect report left reason %s", got.Reason)
	}
}

func (h *unitHarness) pass(t *rapid.T) {
	at := t0.Add(time.Duration(rapid.IntRange(1, 1000).Draw(t, "passAfterMinutes")) * time.Minute)
	was := h.m.status
	h.step(t, "pass", h.u.RecordPass(at), equipment.StatusAvailable)
	if got, ok := h.u.LastPassAt(); (was == equipment.StatusAvailable || was == equipment.StatusAwaitingInspection) && (!ok || !got.Equal(at)) {
		t.Fatalf("last pass = %v %v, want %v", got, ok, at)
	}
}

func (h *unitHarness) fail(t *rapid.T) {
	was := h.m.status
	h.step(t, "fail", h.u.RecordFail(t0), equipment.StatusOutOfService)
	if got, ok := h.u.OutOfService(); (was == equipment.StatusAvailable || was == equipment.StatusAwaitingInspection) && (!ok || got.Reason != equipment.ReasonFailedInspection) {
		t.Fatalf("a failed inspection left reason %s", got.Reason)
	}
}

func (h *unitHarness) ret(t *rapid.T) {
	gate := rapid.Bool().Draw(t, "gate")
	to := equipment.StatusAvailable
	if h.m.requires && gate {
		to = equipment.StatusAwaitingInspection
	}
	h.step(t, "return", h.u.ReturnToService(t0, h.typ, gate), to)
}

func (h *unitHarness) pull(t *rapid.T) {
	h.cov.ran["pull"]++
	events := h.u.PullEvents()
	if len(events) != len(h.m.events) {
		t.Fatalf("PullEvents returned %d events, model expects %d", len(events), len(h.m.events))
	}
	for i, want := range h.m.events {
		var name string
		var status equipment.Status
		var version int64
		switch e := events[i].(type) {
		case equipment.UnitRegistered:
			name, status, version = e.EventName(), e.Status, int64(e.Version)
		case equipment.AvailabilityChanged:
			name, status, version = e.EventName(), e.Status, int64(e.Version)
			if (status == equipment.StatusOutOfService) != (e.Reason != "") {
				t.Fatalf("event %d: reason %q with status %s", i, e.Reason, status)
			}
		default:
			t.Fatalf("event %d has unexpected type %T", i, e)
		}
		if (expectedEvent{name, status, version}) != want {
			t.Fatalf("event %d = %v, want %v", i, expectedEvent{name, status, version}, want)
		}
	}
	h.m.events = nil
	if again := h.u.PullEvents(); again != nil {
		t.Fatalf("a second PullEvents returned %v", again)
	}
}

// check is the invariant run after every action.
func (h *unitHarness) check(t *rapid.T) {
	h.cov.statuses[h.u.Status()]++
	if h.u.Status() != h.m.status || int64(h.u.Version()) != h.m.version {
		t.Fatalf("unit = %s v%d, model %s v%d", h.u.Status(), h.u.Version(), h.m.status, h.m.version)
	}
	oos, inService := h.u.OutOfService()
	if inService != (h.m.status == equipment.StatusOutOfService) || (inService && (!oos.Reason.Valid() || oos.Since.IsZero())) {
		t.Fatalf("out_of_service present = %v with status %s", inService, h.m.status)
	}
	if _, has := h.u.LastPassAt(); has != h.m.hasPass {
		t.Fatalf("last pass present = %v, model %v", has, h.m.hasPass)
	}
	back, err := equipment.RestoreUnit(h.u.Snapshot())
	if err != nil || !reflect.DeepEqual(back.Snapshot(), h.u.Snapshot()) {
		t.Fatalf("Restore(Snapshot(unit)) = %+v, %v; the snapshot %+v", back, err, h.u.Snapshot())
	}
}

func runUnitModel(t *rapid.T, cov *unitCoverage) {
	h := newUnitHarness(t, cov)
	t.Repeat(map[string]func(*rapid.T){
		"take": h.take, "start": h.start, "end": h.end, "return": h.ret, "signon": h.signOn, "signoff": h.signOff, "defect": h.defect, "pass": h.pass, "fail": h.fail, "pull": h.pull, "": h.check,
	})
}

func TestPropUnitAgainstATransitionTable(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runUnitModel(t, newUnitCoverage()) })
}

// TestPropUnitModelCoverage asserts the model test reaches every action both ways and every status.
func TestPropUnitModelCoverage(t *testing.T) {
	cov := newUnitCoverage()
	rapid.Check(t, func(t *rapid.T) { runUnitModel(t, cov) })
	for _, a := range []string{"take", "start", "end", "return", "signon", "signoff", "defect", "pass", "fail"} {
		for _, outcome := range []string{"ok", "refused"} {
			if cov.ran[a+":"+outcome] == 0 {
				t.Errorf("the model test never ran %s with outcome %s", a, outcome)
			}
		}
	}
	for _, name := range []string{"take:badreason", "pull", "signon:gate"} {
		if cov.ran[name] == 0 {
			t.Errorf("the model test never ran %s", name)
		}
	}
	for _, s := range allStatuses {
		if cov.statuses[s] == 0 {
			t.Errorf("the model test never observed status %s", s)
		}
	}
}

// A refused command must leave pending events alone: the model test above compares the whole event list at
// every pull, and this pins the same for one concrete refusal.
func TestRefusedCommandRaisesNoEvent(t *testing.T) {
	u := unitIn(t, equipment.StatusInUse)
	if err := u.StartCharging(t0.Add(time.Hour)); err == nil {
		t.Fatal("StartCharging on an in-use unit was accepted")
	}
	if u.PullEvents() != nil {
		t.Fatal("a refused command raised an event")
	}
}
