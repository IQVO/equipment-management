package session_test

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// world is the set of independent conditions a sign-on can meet. The generator draws one and builds the facts from
// it; the reference below reads the same flags, so the facts are the only thing the package sees.
type world struct {
	noUnit       bool
	status       equipment.Status
	truckType    bool // a powered truck that needs a licence and a check; otherwise a mobile aid that needs neither
	onUnit       string
	elsewhere    bool // the associate has an ACTIVE session on another unit
	licenceCheck bool
	gate         bool
	licence      string // none, valid, revoked, expired, future
	pass         string // none, fresh, stale
}

var worldStatuses = []equipment.Status{equipment.StatusAvailable, equipment.StatusInUse, equipment.StatusAwaitingInspection, equipment.StatusOutOfService, equipment.StatusCharging}

func drawWorld(t *rapid.T) world {
	w := world{
		noUnit: rapid.IntRange(0, 5).Draw(t, "noUnit") == 0, status: rapid.SampledFrom(worldStatuses).Draw(t, "status"), truckType: rapid.IntRange(0, 4).Draw(t, "truck") != 0,
		elsewhere: rapid.Bool().Draw(t, "elsewhere"), licenceCheck: rapid.Bool().Draw(t, "licenceCheck"), gate: rapid.Bool().Draw(t, "gate"),
		licence: rapid.SampledFrom([]string{"none", "valid", "revoked", "expired", "future"}).Draw(t, "licence"),
		pass:    rapid.SampledFrom([]string{"none", "fresh", "stale"}).Draw(t, "pass"),
	}
	if w.status == equipment.StatusInUse {
		w.onUnit = rapid.SampledFrom([]string{"self", "other"}).Draw(t, "onUnit")
	}
	return w
}

// A pass is held only by a status that can hold one; the reference and the facts both go by this.
func (w world) passes() bool {
	return w.status != equipment.StatusAwaitingInspection && w.status != equipment.StatusOutOfService && w.pass != "none"
}

func (w world) facts(t fataler, now time.Time) session.SignOnFacts {
	ty := aid(t)
	if w.truckType {
		ty = truck(t)
	}
	f := session.SignOnFacts{Type: ty, Policy: policyWith(t, settingsOf(w.licenceCheck, w.gate)), Associate: ana}
	if !w.noUnit {
		var pass time.Time
		if w.passes() {
			pass = now.Add(-time.Hour) // fresh under the 8 hour default
			if w.pass == "stale" {
				pass = now.Add(-9 * time.Hour)
			}
		}
		f.Unit = unitIn(t, ty, unitID, w.status, pass)
	}
	switch w.onUnit {
	case "self":
		f.OnUnit = activeSession(t, sessID2, unitID, ana, ty)
	case "other":
		f.OnUnit = activeSession(t, sessID2, unitID, bo, ty)
	}
	if w.elsewhere {
		f.OfAssociate = activeSession(t, sessID2, otherID, ana, ty)
	}
	f.Licence = w.standing(t, ana, now)
	return f
}

func (w world) standing(t fataler, who shared.AssociateID, now time.Time) *licence.Standing {
	switch w.licence {
	case "valid":
		return standing(t, licence.Granted{Associate: who, Qualification: reachQ, ValidFrom: now.Add(-48 * time.Hour), Version: 1})
	case "revoked":
		return standing(t, licence.Revoked{Associate: who, Qualification: reachQ, At: now, Version: 2})
	case "expired":
		return standing(t, licence.Granted{Associate: who, Qualification: reachQ, ValidFrom: now.Add(-48 * time.Hour), ValidUntil: now.Add(-time.Hour), Version: 1})
	case "future":
		return standing(t, licence.Granted{Associate: who, Qualification: reachQ, ValidFrom: now.Add(time.Hour), Version: 1})
	}
	return nil
}

// refusal is one row of the design's table: when it holds, and what it is. Row 2' (the associate is on the unit
// already) is an answer, not a refusal, and is handled by the reference below.
type refusal struct {
	name string
	hit  func(w world) bool
	err  error
}

// refusals is the design's table written out again, in its order: the first row that holds wins.
var refusals = []refusal{
	{"unit unknown", func(w world) bool { return w.noUnit }, session.ErrUnitNotFound},
	{"out of service", func(w world) bool { return w.status == equipment.StatusOutOfService }, session.ErrUnitOutOfService},
	{"in use by another", func(w world) bool { return w.status == equipment.StatusInUse && w.onUnit == "other" }, session.ErrUnitInUse},
	{"already on this unit", func(w world) bool { return w.status == equipment.StatusInUse && w.onUnit == "self" }, nil},
	{"charging", func(w world) bool { return w.status == equipment.StatusCharging }, session.ErrUnitNotAvailable},
	{"awaiting, gate on", func(w world) bool { return w.status == equipment.StatusAwaitingInspection && w.gate }, session.ErrInspectionRequired},
	{"associate elsewhere", func(w world) bool { return w.elsewhere }, session.ErrAssociateAlreadySignedOn},
	{"licence missing", func(w world) bool {
		return w.licenceCheck && w.truckType && (w.licence == "none" || w.licence == "revoked")
	}, session.ErrLicenceMissing},
	{"licence expired", func(w world) bool { return w.licenceCheck && w.truckType && w.licence == "expired" }, session.ErrLicenceExpired},
	{"licence not yet valid", func(w world) bool { return w.licenceCheck && w.truckType && w.licence == "future" }, session.ErrLicenceNotYetValid},
	{"stale or no pass", func(w world) bool { return w.gate && w.truckType && (!w.passes() || w.pass == "stale") }, session.ErrInspectionRequired},
}

// reference returns the row that decides the world: the index of the first that holds, or -1 for a sign-on.
func reference(w world) int {
	for i, r := range refusals {
		if r.hit(w) {
			return i
		}
	}
	return -1
}

// consistent drops worlds no database could hold: an in use unit has its session and no other has one, and the
// associate's session elsewhere is not on a unit that the associate also occupies here.
func (w world) consistent() bool {
	return (!w.elsewhere || w.onUnit != "self") && (!w.noUnit || w.status != equipment.StatusInUse)
}

func countRows(w world, hits map[string]int) {
	holding := 0
	for _, r := range refusals {
		if r.hit(w) {
			holding++
		}
	}
	if holding > 1 {
		hits["several rows hold"]++
	}
}

func checkWorld(t fataler, w world, hits map[string]int) {
	t.Helper()
	now := t0.Add(2 * hour)
	f := w.facts(t, now)
	before := unitVersion(f.Unit)
	s, d, err := session.SignOn(now, sessID, f)
	countRows(w, hits)
	switch row := reference(w); {
	case row < 0:
		hits["sign-on"]++
		checkSignedOn(t, w, f, s, d, err, before)
	case refusals[row].err == nil:
		hits[refusals[row].name]++
		if err != nil || s != f.OnUnit || !d.AlreadySignedOn() || f.Unit.Version() != before {
			t.Fatalf("%+v: SignOn = %v, %v; want the existing session", w, s, err)
		}
	default:
		hits[refusals[row].name]++
		checkRefused(t, w, f, s, err, row, before)
	}
}

func checkSignedOn(t fataler, w world, f session.SignOnFacts, s *session.Session, d session.Decision, err error, before shared.Version) {
	t.Helper()
	if err != nil || s == nil || d.AlreadySignedOn() || f.Unit.Status() != equipment.StatusInUse || f.Unit.Version() != before+1 {
		t.Fatalf("%+v: SignOn = %v, %v; want a new session", w, s, err)
	}
	if wantLicence, wantInspection := w.licenceCheck && w.truckType, w.gate && w.truckType; d.LicenceChecked != wantLicence || d.InspectionChecked != wantInspection {
		t.Fatalf("%+v: decision %+v; want licence %v inspection %v", w, d, wantLicence, wantInspection)
	}
}

func checkRefused(t fataler, w world, f session.SignOnFacts, s *session.Session, err error, row int, before shared.Version) {
	t.Helper()
	if !errors.Is(err, refusals[row].err) || s != nil {
		t.Fatalf("%+v: error = %v, want %v (%s)", w, err, refusals[row].err, refusals[row].name)
	}
	if f.Unit != nil && (f.Unit.Version() != before || f.Unit.PullEvents() != nil) {
		t.Fatalf("%+v: a refusal changed the unit", w)
	}
	// Exactly the first row's error: no other row's error matches.
	for i, r := range refusals {
		if i != row && r.err != nil && r.err != refusals[row].err && errors.Is(err, r.err) {
			t.Fatalf("%+v: error %v also matches %v", w, err, r.err)
		}
	}
}

// TestPropSignOnRefusalOrder: for any combination of conditions, the sign-on is refused with the FIRST row of the
// design's table that holds, or succeeds when none does; a refusal changes nothing. The reference is the table, not
// the package.
func TestPropSignOnRefusalOrder(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		w := drawWorld(t)
		if !w.consistent() {
			t.Skip()
		}
		checkWorld(t, w, map[string]int{})
	})
}

// dimension is one condition of the world with every value it takes.
type dimension []func(*world)

func values[T any](set func(*world, T), vs ...T) dimension {
	d := make(dimension, len(vs))
	for i, v := range vs {
		d[i] = func(w *world) { set(w, v) }
	}
	return d
}

// allWorlds enumerates every combination of the conditions that a database could hold.
func allWorlds() []world {
	dims := []dimension{
		values(func(w *world, v bool) { w.noUnit = v }, false, true),
		values(func(w *world, v equipment.Status) { w.status = v }, worldStatuses...),
		values(func(w *world, v bool) { w.truckType = v }, false, true),
		values(func(w *world, v string) { w.onUnit = v }, "", "self", "other"),
		values(func(w *world, v bool) { w.elsewhere = v }, false, true),
		values(func(w *world, v bool) { w.licenceCheck = v }, false, true),
		values(func(w *world, v bool) { w.gate = v }, false, true),
		values(func(w *world, v string) { w.licence = v }, "none", "valid", "revoked", "expired", "future"),
		values(func(w *world, v string) { w.pass = v }, "none", "fresh", "stale"),
	}
	worlds := []world{{}}
	for _, d := range dims {
		next := make([]world, 0, len(worlds)*len(d))
		for _, w := range worlds {
			for _, set := range d {
				set(&w)
				next = append(next, w)
			}
		}
		worlds = next
	}
	out := worlds[:0]
	for _, w := range worlds {
		if w.consistent() && (w.onUnit != "") == (w.status == equipment.StatusInUse) {
			out = append(out, w)
		}
	}
	return out
}

// TestEveryWorldIsDecidedByTheFirstRowThatHolds runs the order check over all combinations, and asserts the
// combinations reach every row as the deciding one, a sign-on, and worlds where several rows hold at once (where
// only the order tells them apart).
func TestEveryWorldIsDecidedByTheFirstRowThatHolds(t *testing.T) {
	hits := map[string]int{}
	worlds := allWorlds()
	for _, w := range worlds {
		checkWorld(t, w, hits)
	}
	for _, r := range refusals {
		if hits[r.name] == 0 {
			t.Errorf("no world was decided by %q", r.name)
		}
	}
	for _, name := range []string{"sign-on", "several rows hold"} {
		if hits[name] == 0 {
			t.Errorf("no world was %q", name)
		}
	}
	t.Logf("%d worlds, %v", len(worlds), hits)
}
