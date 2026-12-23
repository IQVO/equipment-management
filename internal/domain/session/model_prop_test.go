package session_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The session machine is tested against a model that keeps nothing but plain values: the unit's status and version,
// who is signed on, the instant of the last pass, the policy switches, each associate's licence and the clock. The
// reference for a sign-on is the design's refusal table (the `refusals` of decide_prop_test.go), read through a
// `world` built from the model, never from the package's objects.

type model struct {
	status   equipment.Status
	version  int64
	active   shared.AssociateID // who is signed on; empty for nobody
	startedA time.Time          // when the active session started
	passAt   time.Time          // zero: no pass
	licence  map[shared.AssociateID]string
	busy     map[shared.AssociateID]bool // signed on to some other unit
	check    bool
	gate     bool
	now      time.Time
	wantSess []string
	wantUnit []string
}

type machine struct {
	m    *model
	u    *equipment.Unit
	ty   *equipment.Type
	last *session.Session   // the most recent session, active or ended
	all  []*session.Session // every session the machine started
	ran  map[string]int
}

var associates = []shared.AssociateID{ana, bo}

func newMachine(t *rapid.T, ran map[string]int) *machine {
	ty := truck(t)
	status := rapid.SampledFrom([]equipment.Status{equipment.StatusAvailable, equipment.StatusAvailable, equipment.StatusAwaitingInspection, equipment.StatusCharging, equipment.StatusOutOfService}).Draw(t, "start")
	var pass time.Time
	if (status == equipment.StatusAvailable || status == equipment.StatusCharging) && rapid.Bool().Draw(t, "startPass") {
		pass = t0.Add(-time.Hour)
	}
	m := &model{status: status, version: 3, passAt: pass, now: t0, licence: map[shared.AssociateID]string{ana: "none", bo: "none"}, busy: map[shared.AssociateID]bool{}}
	return &machine{m: m, u: unitIn(t, ty, unitID, status, pass), ty: ty, ran: ran}
}

// world reads the model as the conditions the refusal table is written in.
func (h *machine) world(who shared.AssociateID) world {
	w := world{status: h.m.status, truckType: true, elsewhere: h.m.busy[who], licenceCheck: h.m.check, gate: h.m.gate, licence: h.m.licence[who], pass: "none"}
	switch {
	case h.m.active == who:
		w.onUnit = "self"
	case h.m.active != "":
		w.onUnit = "other"
	}
	if !h.m.passAt.IsZero() && h.m.status != equipment.StatusAwaitingInspection && h.m.status != equipment.StatusOutOfService {
		w.pass = "stale"
		if h.m.now.Before(h.m.passAt.Add(8 * hour)) {
			w.pass = "fresh"
		}
	}
	return w
}

func (h *machine) facts(t fataler, who shared.AssociateID) session.SignOnFacts {
	f := session.SignOnFacts{Unit: h.u, Type: h.ty, Policy: policyWith(t, settingsOf(h.m.check, h.m.gate)), Associate: who}
	if h.m.active != "" {
		f.OnUnit = h.last
	}
	if h.m.busy[who] {
		f.OfAssociate = activeSession(t, sessID2, otherID, who, h.ty)
	}
	w := world{licence: h.m.licence[who]}
	f.Licence = w.standing(t, who, h.m.now)
	return f
}

func (h *machine) signOn(t *rapid.T) {
	who := rapid.SampledFrom(associates).Draw(t, "who")
	w := h.world(who)
	if !w.consistent() {
		t.Skip()
	}
	row := reference(w)
	id := shared.SessionID(fmt.Sprintf("0194f3c2-7b1a-7c3e-8a5d-%012x", len(h.all)+0xa0))
	s, _, err := session.SignOn(h.m.now, id, h.facts(t, who))
	switch {
	case row < 0:
		h.ran["sign-on"]++
		if err != nil || s == nil || !s.Active() {
			t.Fatalf("sign-on of %s refused: %v (model %+v)", who, err, w)
		}
		h.all, h.last = append(h.all, s), s
		h.m.status, h.m.active, h.m.startedA = equipment.StatusInUse, who, h.m.now
		h.m.version++
		h.m.wantSess = append(h.m.wantSess, "on:"+string(who))
		h.m.wantUnit = append(h.m.wantUnit, fmt.Sprintf("%s->IN_USE v%d", w.status, h.m.version))
	case refusals[row].err == nil:
		h.ran["already signed on"]++
		if err != nil || s != h.last || !s.Active() {
			t.Fatalf("sign-on of %s on its own unit = %v, %v", who, s, err)
		}
	default:
		h.ran["refused:"+refusals[row].name]++
		isErr(t, "sign-on of "+string(who)+" ("+refusals[row].name+")", err, refusals[row].err)
	}
}

// release applies what ending the session does to the model.
func (h *machine) release(reason session.Reason) {
	h.m.wantSess = append(h.m.wantSess, fmt.Sprintf("off:%s:%s", h.m.active, reason))
	to := reason.UnitStatusAfter()
	h.m.version++
	h.m.wantUnit = append(h.m.wantUnit, fmt.Sprintf("IN_USE->%s v%d", to, h.m.version))
	h.m.status, h.m.active = to, ""
	if to == equipment.StatusOutOfService {
		h.m.passAt = time.Time{}
	}
}

func (h *machine) signOff(t *rapid.T) {
	if h.last == nil {
		t.Skip()
	}
	reason := rapid.SampledFrom([]session.Reason{session.ReasonOperator, session.ReasonSupervisor, session.ReasonSessionExpired, session.ReasonLicenceRevoked, session.ReasonLicenceExpired, session.ReasonUnitOutOfService}).Draw(t, "reason")
	ended, err := h.last.SignOff(h.m.now, reason, h.u)
	switch {
	case reason == session.ReasonUnitOutOfService:
		h.ran["signoff:bad reason"]++
		isErr(t, "sign-off for UNIT_OUT_OF_SERVICE", err, session.ErrInvalidReason)
	case h.m.active == "":
		h.ran["signoff:already ended"]++
		if ended || err != nil {
			t.Fatalf("sign-off of an ended session = %v, %v", ended, err)
		}
	default:
		h.ran["signoff:ok"]++
		if !ended || err != nil {
			t.Fatalf("sign-off = %v, %v", ended, err)
		}
		h.release(reason)
	}
}

func (h *machine) takeOut(t *rapid.T) {
	reason := rapid.SampledFrom([]equipment.OutOfServiceReason{equipment.ReasonRepair, equipment.ReasonDamage, equipment.ReasonMaintenance, equipment.ReasonOther, equipment.ReasonDefectReported, ""}).Draw(t, "oos")
	var active *session.Session
	if h.m.active != "" {
		active = h.last
	}
	ended, err := session.TakeOutOfService(h.m.now, h.u, active, reason)
	switch {
	case !reason.Commandable():
		h.ran["take:bad reason"]++
		isErr(t, "take out of service for "+string(reason), err, equipment.ErrInvalidReason)
	case h.m.status == equipment.StatusOutOfService:
		h.ran["take:already"]++
		isErr(t, "take out of service twice", err, equipment.ErrAlreadyOutOfService)
	default:
		h.ran["take:ok"]++
		if err != nil || ended != (h.m.active != "") {
			t.Fatalf("take out of service = %v, %v with active %q", ended, err, h.m.active)
		}
		h.takeOutOfService()
	}
}

// takeOutOfService is the model's move to OUT_OF_SERVICE, ending the session first when there is one.
func (h *machine) takeOutOfService() {
	if h.m.active != "" {
		h.release(session.ReasonUnitOutOfService)
		return
	}
	h.m.version++
	h.m.wantUnit = append(h.m.wantUnit, fmt.Sprintf("%s->OUT_OF_SERVICE v%d", h.m.status, h.m.version))
	h.m.status, h.m.passAt = equipment.StatusOutOfService, time.Time{}
}

func (h *machine) defect(t *rapid.T) {
	var active *session.Session
	if h.m.active != "" {
		active = h.last
	}
	ended, err := session.ReportDefect(h.m.now, h.u, active)
	if h.m.status != equipment.StatusInUse {
		h.ran["defect:refused"]++
		isErr(t, "defect report outside a session", err, equipment.ErrIllegalTransition)
		return
	}
	h.ran["defect:ok"]++
	if err != nil || !ended {
		t.Fatalf("defect report = %v, %v", ended, err)
	}
	h.release(session.ReasonUnitOutOfService)
}

// unitMove is the unit's own commands, which the session package leaves to the unit and the model repeats here.
func (h *machine) unitMove(t *rapid.T) {
	gate := rapid.Bool().Draw(t, "returnGate")
	switch rapid.SampledFrom([]string{"return", "start", "end"}).Draw(t, "unitCmd") {
	case "return":
		err := h.u.ReturnToService(h.m.now, h.ty, gate)
		if h.m.status != equipment.StatusOutOfService {
			isErr(t, "return", err, equipment.ErrNotOutOfService)
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		to := equipment.StatusAvailable
		if gate {
			to = equipment.StatusAwaitingInspection
		}
		h.moveUnit(to)
		h.m.passAt = time.Time{}
	case "start":
		h.charge(t, h.u.StartCharging(h.m.now), equipment.StatusAvailable, equipment.StatusCharging)
	default:
		h.charge(t, h.u.EndCharging(h.m.now), equipment.StatusCharging, equipment.StatusAvailable)
	}
}

func (h *machine) charge(t *rapid.T, err error, from, to equipment.Status) {
	if h.m.status != from {
		isErr(t, "charging command from "+string(h.m.status), err, equipment.ErrIllegalTransition)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	h.moveUnit(to)
}

func (h *machine) moveUnit(to equipment.Status) {
	h.m.version++
	h.m.wantUnit = append(h.m.wantUnit, fmt.Sprintf("%s->%s v%d", h.m.status, to, h.m.version))
	h.m.status = to
}

// sweep ends the active session once it is due, as the application's sweep does.
func (h *machine) sweep(t *rapid.T) {
	if h.last == nil || h.m.active == "" {
		t.Skip()
	}
	if rapid.Bool().Draw(t, "waitForTheCap") {
		h.m.now = h.m.now.Add(12 * hour)
	}
	due := !h.m.startedA.Add(12 * hour).After(h.m.now)
	if got := h.last.Due(h.m.now, 12*hour); got != due {
		t.Fatalf("Due = %v, the model says %v (started %v, now %v)", got, due, h.m.startedA, h.m.now)
	}
	if !due {
		return
	}
	h.ran["sweep:ended"]++
	if ended, err := h.last.SignOff(h.m.now, session.ReasonSessionExpired, h.u); !ended || err != nil {
		t.Fatalf("sweep = %v, %v", ended, err)
	}
	h.release(session.ReasonSessionExpired)
}

func (h *machine) world2(t *rapid.T) {
	switch rapid.SampledFrom([]string{"policy", "licence", "busy", "advance"}).Draw(t, "env") {
	case "policy":
		h.m.check, h.m.gate = rapid.Bool().Draw(t, "check"), rapid.Bool().Draw(t, "gate")
	case "licence":
		h.m.licence[rapid.SampledFrom(associates).Draw(t, "licenceOf")] = rapid.SampledFrom([]string{"none", "valid", "revoked", "expired", "future"}).Draw(t, "licence")
	case "busy":
		who := rapid.SampledFrom(associates).Draw(t, "busyWho")
		h.m.busy[who] = !h.m.busy[who]
	default:
		h.m.now = h.m.now.Add(time.Duration(rapid.SampledFrom([]int{1, 3, 7, 12, 13}).Draw(t, "hours")) * hour)
	}
}

// check is the invariant run after every action: the machine and the model agree, the events are exactly the ones
// the model expects, at most one session is active and an ended session never changes.
func (h *machine) check(t *rapid.T) {
	if h.u.Status() != h.m.status || int64(h.u.Version()) != h.m.version {
		t.Fatalf("unit = %s v%d, model %s v%d", h.u.Status(), h.u.Version(), h.m.status, h.m.version)
	}
	h.checkEvents(t)
	active := 0
	for _, s := range h.all {
		if s.Active() {
			active++
			if s != h.last || s.Associate() != h.m.active || s.Version() != 1 {
				t.Fatalf("active session %+v, model says %q is signed on", s.Snapshot(), h.m.active)
			}
		} else {
			h.checkImmutable(t, s)
		}
	}
	if (active == 1) != (h.m.status == equipment.StatusInUse) || active > 1 || (h.m.active != "") != (active == 1) {
		t.Fatalf("%d active sessions with the unit %s and %q signed on", active, h.m.status, h.m.active)
	}
	if back, err := equipment.RestoreUnit(h.u.Snapshot()); err != nil || !reflect.DeepEqual(back.Snapshot(), h.u.Snapshot()) {
		t.Fatalf("Restore(Snapshot(unit)) = %v, %v", back, err)
	}
}

func (h *machine) checkEvents(t *rapid.T) {
	var gotSess, gotUnit []string
	for _, s := range h.all {
		for _, e := range s.PullEvents() {
			switch e := e.(type) {
			case session.SignedOn:
				gotSess = append(gotSess, "on:"+string(e.AssociateID))
			case session.SignedOff:
				gotSess = append(gotSess, fmt.Sprintf("off:%s:%s", e.AssociateID, e.Reason))
				if e.UnitStatus != e.Reason.UnitStatusAfter() || e.Version != 2 {
					t.Fatalf("SignedOff = %+v", e)
				}
			}
		}
	}
	for _, e := range h.u.PullEvents() {
		av := e.(equipment.AvailabilityChanged)
		gotUnit = append(gotUnit, fmt.Sprintf("%s->%s v%d", av.PreviousStatus, av.Status, av.Version))
	}
	if !slices.Equal(gotSess, h.m.wantSess) {
		t.Fatalf("session events %v, model expects %v", gotSess, h.m.wantSess)
	}
	if !slices.Equal(gotUnit, h.m.wantUnit) {
		t.Fatalf("unit events %v, model expects %v", gotUnit, h.m.wantUnit)
	}
	h.m.wantSess, h.m.wantUnit = nil, nil
}

// checkImmutable: an ended session round-trips and stays as it is however it is ended again.
func (h *machine) checkImmutable(t *rapid.T, s *session.Session) {
	before := s.Snapshot()
	for _, r := range []session.Reason{session.ReasonOperator, session.ReasonUnitOutOfService} {
		if ended, err := s.End(h.m.now, r); ended || err != nil {
			t.Fatalf("End(%s) of an ended session = %v, %v", r, ended, err)
		}
	}
	if s.PullEvents() != nil || !reflect.DeepEqual(s.Snapshot(), before) {
		t.Fatalf("an ended session changed: %+v -> %+v", before, s.Snapshot())
	}
	if back, err := session.Restore(before); err != nil || !reflect.DeepEqual(back.Snapshot(), before) {
		t.Fatalf("Restore(Snapshot) = %v, %v", back, err)
	}
}

func runSessionModel(t *rapid.T, ran map[string]int) {
	h := newMachine(t, ran)
	t.Repeat(map[string]func(*rapid.T){
		"signon": h.signOn, "signoff": h.signOff, "take": h.takeOut, "defect": h.defect, "unit": h.unitMove, "sweep": h.sweep, "env": h.world2, "": h.check,
	})
}

func TestPropSessionAgainstAReferenceModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runSessionModel(t, map[string]int{}) })
}

// TestPropSessionModelCoverage asserts the generators drive the machine through each kind of step.
func TestPropSessionModelCoverage(t *testing.T) {
	ran := map[string]int{}
	rapid.Check(t, func(t *rapid.T) { runSessionModel(t, ran) })
	for _, step := range []string{"sign-on", "already signed on", "signoff:ok", "signoff:already ended", "signoff:bad reason", "take:ok", "take:already", "take:bad reason",
		"defect:ok", "defect:refused", "sweep:ended", "refused:out of service", "refused:in use by another", "refused:charging", "refused:associate elsewhere"} {
		if ran[step] == 0 {
			t.Errorf("the model test never ran %q", step)
		}
	}
}
