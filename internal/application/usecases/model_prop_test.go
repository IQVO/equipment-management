package usecases_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// The reference below is the design written down again as plain values: what each command must answer and what it
// must leave behind, with none of the domain's code. The model test runs random command sequences through the real
// service over the twin and through the reference, and compares the slug of every answer, the events every command
// raised, and the state of every type, unit and inspection after every step.

const (
	modelSites = 2
	modelPins  = 2 // checklist versions 1 and 2 of "pre-use"
)

// The pool of definitions of the two type codes. A definition is what the model calls a variant.
type modelDef struct {
	class    string
	requires bool
	pin      int  // 0 none
	invalid  bool // the domain refuses it
}

var typePool = map[string][]modelDef{
	"cart":  {{class: "MOBILE_AID"}, {class: "MOBILE_AID"}, {class: "DEVICE"}},
	"truck": {{class: "POWERED_TRUCK", requires: true, pin: 1}, {class: "POWERED_TRUCK", requires: true, pin: 2}, {class: "POWERED_TRUCK", requires: true, invalid: true}, {class: "MOBILE_AID"}},
}

// input renders variant v of the code as a service input. The two cart variants differ in their name only.
func typeInputOf(code string, v int) usecases.TypeInput {
	d := typePool[code][v]
	in := usecases.TypeInput{Code: code, Name: fmt.Sprintf("%s variant %d", code, v), Class: d.class, RequiresPreUseCheck: d.requires}
	if d.requires && !d.invalid {
		in.LicenceQualification = "licence-" + code
	}
	if d.pin > 0 {
		in.ChecklistTemplateID, in.ChecklistTemplateVersion = "pre-use", d.pin
	}
	return in
}

type modelType struct {
	variant int
	version int64
}

type modelUnit struct {
	site, code  string
	typeCode    string
	status      string
	version     int64
	hasPass     bool
	passAt      time.Time
	oos         string // the reason, while out of service
	inspections int
}

type modelSite struct {
	gate    bool
	hours   int
	licence bool
	cap     int
	version int64
}

type model struct {
	types     map[string]*modelType
	units     map[string]*modelUnit // key site/code
	sites     map[string]*modelSite
	published int // versions 1..published of "pre-use" exist
	now       time.Time
	sessions  []*modelSession          // in the order they were created: session n has the n-th session id
	lic       map[string]*modelLicence // key associate|qualification
	feedLive  bool
}

func newModel() *model {
	return &model{types: map[string]*modelType{}, units: map[string]*modelUnit{}, now: t0, lic: map[string]*modelLicence{},
		sites: map[string]*modelSite{"WH1": {hours: 8, cap: 12}, "WH2": {hours: 8, cap: 12}}}
}

func unitKey(site, code string) string { return site + "/" + code }

func (m *model) def(code string) modelDef { return typePool[code][m.types[code].variant] }

// outcome is what a command is expected to answer and raise: an empty slug is success.
type outcome struct {
	slug   string
	events []string
}

func fail(slug string) outcome { return outcome{slug: slug} }

func (m *model) templateKnown(pin int) bool { return pin == 0 || pin <= m.published }

func (m *model) define(code string, v int) outcome {
	d := typePool[code][v]
	switch {
	case d.invalid:
		return fail("invalid-type")
	case m.types[code] != nil:
		return fail("type-already-defined")
	case !m.templateKnown(d.pin):
		return fail("unknown-template")
	}
	m.types[code] = &modelType{variant: v, version: 1}
	return outcome{events: []string{"TypeDefined"}}
}

func (m *model) hasUnits(code string) bool {
	for _, u := range m.units {
		if u.typeCode == code {
			return true
		}
	}
	return false
}

func (m *model) redefine(code string, v int, version int64) outcome {
	d := typePool[code][v]
	cur := m.types[code]
	switch {
	case cur == nil:
		return fail("not-found")
	case cur.version != version:
		return fail("concurrent-update")
	case d.invalid:
		return fail("invalid-type")
	case m.hasUnits(code) && m.def(code).class != d.class:
		return fail("type-has-units")
	case cur.variant == v:
		return fail("no-change")
	case !m.templateKnown(d.pin):
		return fail("unknown-template")
	}
	cur.variant, cur.version = v, cur.version+1
	return outcome{events: []string{"TypeDefined"}}
}

func (m *model) register(site, code, typeCode string) outcome {
	switch {
	case m.types[typeCode] == nil:
		return fail("type-not-found")
	case m.units[unitKey(site, code)] != nil:
		return fail("unit-already-registered")
	}
	status := "AVAILABLE"
	if m.def(typeCode).requires && m.sites[site].gate {
		status = "AWAITING_INSPECTION"
	}
	m.units[unitKey(site, code)] = &modelUnit{site: site, code: code, typeCode: typeCode, status: status, version: 1}
	return outcome{events: []string{"UnitRegistered"}}
}

func (m *model) take(site, code, reason string) outcome {
	commandable := slices.Contains([]string{"REPAIR", "DAMAGE", "MAINTENANCE", "OTHER"}, reason)
	u := m.units[unitKey(site, code)]
	switch {
	case !commandable:
		return fail("unknown-out-of-service-reason")
	case u == nil:
		return fail("not-found")
	case u.status == "OUT_OF_SERVICE":
		return fail("already-out-of-service")
	}
	return m.leaveService(u, reason)
}

func (m *model) ret(site, code string) outcome {
	u := m.units[unitKey(site, code)]
	switch {
	case u == nil:
		return fail("not-found")
	case u.status != "OUT_OF_SERVICE":
		return fail("not-out-of-service")
	}
	u.status, u.oos, u.hasPass, u.version = "AVAILABLE", "", false, u.version+1
	if m.def(u.typeCode).requires && m.sites[site].gate {
		u.status = "AWAITING_INSPECTION"
	}
	return outcome{events: []string{"AvailabilityChanged"}}
}

func (m *model) charge(site, code string, start bool) outcome {
	u := m.units[unitKey(site, code)]
	from, to := "AVAILABLE", "CHARGING"
	if !start {
		from, to = to, from
	}
	switch {
	case u == nil:
		return fail("not-found")
	case u.status != from:
		return fail("illegal-transition")
	}
	u.status, u.version = to, u.version+1
	return outcome{events: []string{"AvailabilityChanged"}}
}

// answerKinds are the answer sets a submission may carry against the checklist (horn and brakes required, horn
// takes no N/A, mirror optional) and what each is worth.
var answerKinds = map[string]struct {
	answers map[string]string
	result  string // PASS, FAIL or the slug of the refusal
}{
	"all-ok":     {map[string]string{"horn": "OK", "brakes": "OK"}, "PASS"},
	"advisory":   {map[string]string{"horn": "OK", "brakes": "OK", "mirror": "DEFECT"}, "PASS"},
	"brakes-n-a": {map[string]string{"horn": "OK", "brakes": "NOT_APPLICABLE"}, "PASS"},
	"fail-horn":  {map[string]string{"horn": "DEFECT", "brakes": "OK"}, "FAIL"},
	"fail-both":  {map[string]string{"horn": "DEFECT", "brakes": "DEFECT", "mirror": "OK"}, "FAIL"},
	"missing":    {map[string]string{"horn": "OK"}, "required-item-unanswered"},
	"unknown":    {map[string]string{"horn": "OK", "brakes": "OK", "wheel": "OK"}, "unknown-item"},
	"bad-answer": {map[string]string{"horn": "MAYBE", "brakes": "OK"}, "invalid-answer"},
	"horn-n-a":   {map[string]string{"horn": "NOT_APPLICABLE", "brakes": "OK"}, "not-applicable-not-allowed"},
}

var answerKindNames = func() []string {
	names := make([]string, 0, len(answerKinds))
	for k := range answerKinds {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}()

func (m *model) submit(site, code string, version int, kind string, associate string) outcome {
	u := m.units[unitKey(site, code)]
	k := answerKinds[kind]
	switch {
	case associate == "":
		return fail("invalid-associate-id")
	case u == nil:
		return fail("not-found")
	case !m.def(u.typeCode).requires:
		return fail("inspection-not-required")
	case u.status == "OUT_OF_SERVICE":
		return fail("unit-out-of-service")
	case u.status == "IN_USE":
		return fail("unit-in-use")
	case u.status == "CHARGING":
		return fail("unit-not-available")
	case version != m.def(u.typeCode).pin:
		return fail("template-version-stale")
	case k.result != "PASS" && k.result != "FAIL":
		return fail(k.result)
	}
	u.inspections++
	u.version++
	events := []string{"PreUseInspectionRecorded"}
	switch {
	case k.result == "FAIL":
		u.status, u.oos, u.hasPass = "OUT_OF_SERVICE", "FAILED_INSPECTION", false
		events = append(events, "AvailabilityChanged")
	case u.status == "AWAITING_INSPECTION":
		u.status, u.hasPass, u.passAt = "AVAILABLE", true, m.now
		events = append(events, "AvailabilityChanged")
	default:
		u.hasPass, u.passAt = true, m.now
	}
	return outcome{events: events}
}

// ---- the harness --------------------------------------------------------------------------------------------------

type modelRun struct {
	t   *rapid.T
	f   *fixture
	m   *model
	cov map[string]int
}

func (r *modelRun) check(what string, err error, want outcome) {
	r.t.Helper()
	got := slug(err)
	if err == nil {
		got = ""
	}
	if got != want.slug {
		r.t.Fatalf("%s: slug %q (%v), the reference says %q", what, got, err, want.slug)
	}
	events := r.f.events()
	if len(events)+len(want.events) > 0 && !slices.Equal(events, want.events) {
		r.t.Fatalf("%s: events %v, the reference says %v", what, events, want.events)
	}
	kind := "refused"
	if want.slug == "" {
		kind = "ok"
	}
	r.cov[what+":"+kind]++
	if want.slug != "" {
		r.cov["slug:"+want.slug]++
	}
}

func (r *modelRun) pickCode() string {
	return rapid.SampledFrom([]string{"cart", "truck"}).Draw(r.t, "typeCode")
}

func (r *modelRun) pickSite() string {
	return rapid.SampledFrom([]string{"WH1", "WH2"}).Draw(r.t, "site")
}

func (r *modelRun) pickUnit() (string, string) {
	return r.pickSite(), rapid.SampledFrom([]string{"U1", "U2"}).Draw(r.t, "unit")
}

func (r *modelRun) doDefine(code string, v int) {
	_, err := r.f.svc.DefineType(context.Background(), typeInputOf(code, v))
	r.check("define", err, r.m.define(code, v))
}

func (r *modelRun) doRegister(site, code, typeCode string) {
	_, err := r.f.svc.RegisterUnit(context.Background(), site, code, typeCode)
	r.check("register", err, r.m.register(site, code, typeCode))
}

// seed starts a run from a world where the interesting commands can succeed: a published checklist, both types and a
// unit of each at each site. The reference replays every command, so the seeding is checked like any other step.
func (r *modelRun) seed() {
	r.publishVersion(1)
	r.doDefine("cart", 0)
	r.doDefine("truck", 0)
	for _, site := range []string{"WH1", "WH2"} {
		r.doRegister(site, "U1", "truck")
		r.doRegister(site, "U2", "cart")
	}
	if rapid.Bool().Draw(r.t, "licences") {
		r.seedLicences()
	}
}

func (r *modelRun) step() {
	ctx := context.Background()
	r.m.now = r.m.now.Add(time.Duration(rapid.IntRange(1, 90).Draw(r.t, "minutes")) * time.Minute)
	r.f.clock.Set(r.m.now)
	switch op := rapid.SampledFrom([]string{"define", "redefine", "publish", "register", "take", "return", "start", "end", "submit", "submit", "submit", "policy", "signon", "signon", "signon", "signoff", "force", "defect", "grant", "revoke", "sweep"}).Draw(r.t, "op"); op {
	case "define":
		code := r.pickCode()
		r.doDefine(code, rapid.IntRange(0, len(typePool[code])-1).Draw(r.t, "variant"))
	case "redefine":
		r.doRedefine()
	case "publish":
		r.publishVersion(rapid.IntRange(1, modelPins+1).Draw(r.t, "publishVersion"))
	case "register":
		site, code := r.pickUnit()
		r.doRegister(site, code, r.pickCode())
	case "take":
		r.doTake()
	case "return":
		site, code := r.pickUnit()
		_, err := r.f.svc.ReturnUnitToService(ctx, site, code)
		r.check(op, err, r.m.ret(site, code))
	case "start", "end":
		site, code := r.pickUnit()
		var err error
		if op == "start" {
			_, err = r.f.svc.StartCharging(ctx, site, code)
		} else {
			_, err = r.f.svc.EndCharging(ctx, site, code)
		}
		r.check(op, err, r.m.charge(site, code, op == "start"))
	case "submit":
		r.submit()
	default:
		r.stepSessions(op)
	}
}

func (r *modelRun) doRedefine() {
	code := r.pickCode()
	v := rapid.IntRange(0, len(typePool[code])-1).Draw(r.t, "variant")
	version := int64(rapid.IntRange(1, 4).Draw(r.t, "expectedVersion"))
	if cur := r.m.types[code]; cur != nil && rapid.Bool().Draw(r.t, "currentVersion") {
		version = cur.version
	}
	_, err := r.f.svc.RedefineType(context.Background(), typeInputOf(code, v), version)
	r.check("redefine", err, r.m.redefine(code, v, version))
}

func (r *modelRun) doTake() {
	site, code := r.pickUnit()
	reason := rapid.SampledFrom([]string{"REPAIR", "DAMAGE", "MAINTENANCE", "OTHER", "FAILED_INSPECTION", "BOGUS"}).Draw(r.t, "reason")
	before := r.m.units[unitKey(site, code)]
	wasInUse := before != nil && before.status == "IN_USE"
	_, err := r.f.svc.TakeUnitOutOfService(context.Background(), site, code, reason)
	r.check("take", err, r.m.take(site, code, reason))
	if wasInUse && err == nil {
		r.cov["take:ends-a-session"]++
	}
}

func (r *modelRun) publishVersion(v int) {
	r.t.Helper()
	next := r.m.published + 1
	_, err := r.f.svc.PublishTemplate(context.Background(), checklist(v))
	want := outcome{}
	switch {
	case v > next:
		want = fail("template-version-gap")
	case v == next:
		r.m.published = v
	}
	r.check("publish", err, want)
}

func (r *modelRun) submit() {
	site, code := r.pickUnit()
	version := rapid.SampledFrom([]int{1, 1, 1, 2, 0}).Draw(r.t, "checklistVersion")
	kind := rapid.SampledFrom(append([]string{"all-ok", "all-ok", "all-ok", "fail-horn"}, answerKindNames...)).Draw(r.t, "answers")
	associate := rapid.SampledFrom([]string{"A-1", "A-1", "A-2", ""}).Draw(r.t, "associate")
	got, err := r.f.svc.SubmitInspection(context.Background(), usecases.SubmitInspectionInput{
		Site: site, UnitCode: code, AssociateID: associate, TemplateVersion: version, Answers: answerKinds[kind].answers,
	})
	r.check("submit", err, r.m.submit(site, code, version, kind, associate))
	if err != nil {
		return
	}
	// A pass says until when it covers a sign-on, by the window of the site as it is now; a fail says nothing.
	if result := answerKinds[kind].result; got.Inspection.Result != result {
		r.t.Fatalf("result %s, the reference says %s", got.Inspection.Result, result)
	} else if until := r.m.now.Add(time.Duration(r.m.sites[site].hours) * time.Hour); (result == "PASS") != (got.ValidUntil != nil) || (got.ValidUntil != nil && !got.ValidUntil.Equal(until)) {
		r.t.Fatalf("valid until %v after a %s with a %d hour window at %v", got.ValidUntil, result, r.m.sites[site].hours, r.m.now)
	}
}

// compare checks the whole state of the service against the model.
func (r *modelRun) compare() {
	r.compareTypes()
	for key, mu := range r.m.units {
		r.compareUnit(key, mu)
	}
	r.compareSessions()
	assertLockOrder(r.t, r.f.store)
	ctx := context.Background()
	for s := 1; s <= modelSites; s++ {
		site := fmt.Sprintf("WH%d", s)
		want := 0
		for _, mu := range r.m.units {
			if mu.site == site {
				want++
			}
		}
		if page, err := r.f.svc.ListUnits(ctx, usecases.ListUnitsQuery{Site: site}); err != nil || len(page.Items) != want {
			r.t.Fatalf("ListUnits(%s) = %d items, %v; model %d", site, len(page.Items), err, want)
		}
	}
}

func (r *modelRun) compareTypes() {
	ctx := context.Background()
	for code, mt := range r.m.types {
		got, err := r.f.svc.GetType(ctx, code)
		if err != nil || got.Version != mt.version || got.Class != typePool[code][mt.variant].class || got.ChecklistTemplateVersion != typePool[code][mt.variant].pin {
			r.t.Fatalf("type %s = %+v, %v; model %+v", code, got, err, mt)
		}
	}
	if page, err := r.f.svc.ListTypes(ctx, usecases.ListTypesQuery{}); err != nil || len(page.Items) != len(r.m.types) {
		r.t.Fatalf("ListTypes = %d items, %v; model %d", len(page.Items), err, len(r.m.types))
	}
}

func (r *modelRun) compareUnit(key string, mu *modelUnit) {
	ctx := context.Background()
	got, err := r.f.svc.GetUnit(ctx, mu.site, mu.code)
	if err != nil {
		r.t.Fatalf("unit %s: %v", key, err)
	}
	oos := ""
	if got.OutOfService != nil {
		oos = got.OutOfService.Reason
	}
	if got.Status != mu.status || got.Version != mu.version || oos != mu.oos || (got.LastPassAt != nil) != mu.hasPass || got.TypeCode != mu.typeCode {
		r.t.Fatalf("unit %s = %+v, model %+v", key, got, mu)
	}
	if mu.hasPass {
		until := mu.passAt.Add(time.Duration(r.m.sites[mu.site].hours) * time.Hour)
		if !got.LastPassAt.Equal(mu.passAt) || !got.InspectionValidUntil.Equal(until) {
			r.t.Fatalf("unit %s pass %v valid until %v; model pass %v valid until %v", key, got.LastPassAt, got.InspectionValidUntil, mu.passAt, until)
		}
	}
	page, err := r.f.svc.ListInspections(ctx, usecases.ListInspectionsQuery{Site: mu.site, UnitCode: mu.code})
	if err != nil || len(page.Items) != mu.inspections {
		r.t.Fatalf("unit %s has %d inspections (%v), model %d", key, len(page.Items), err, mu.inspections)
	}
}

func runModel(t *rapid.T, cov map[string]int) {
	r := &modelRun{t: t, f: newFixture(t), m: newModel(), cov: cov}
	if rapid.Bool().Draw(t, "seeded") {
		r.seed()
	}
	t.Repeat(map[string]func(*rapid.T){
		"step": func(t *rapid.T) { r.t = t; r.step() },
		"":     func(t *rapid.T) { r.t = t; r.compare() },
	})
}

func TestPropServiceAgainstAReferenceModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runModel(t, map[string]int{}) })
}

// wantedCoverage lists what the generator must reach: every command accepted and refused, each refusal the design
// names, and the stand-ins for the later changes.
func wantedCoverage() []string {
	var want []string
	for _, op := range []string{"define", "redefine", "publish", "register", "take", "return", "start", "end", "submit", "signon", "signoff", "force", "defect", "policy", "grant", "revoke", "sweep"} {
		want = append(want, op+":ok", op+":refused")
	}
	for _, slug := range []string{
		"type-already-defined", "invalid-type", "unknown-template", "not-found", "concurrent-update", "type-has-units", "no-change", "type-not-found",
		"unit-already-registered", "unknown-out-of-service-reason", "already-out-of-service", "not-out-of-service", "illegal-transition", "unit-in-use",
		"associate-already-signed-on", "inspection-required", "licence-missing", "licence-expired", "licence-not-yet-valid", "invalid-station-id", "invalid-reason-code",
		"invalid-policy", "licence-feed-not-live", "invalid-licence-event",
		"unit-out-of-service", "unit-not-available", "inspection-not-required", "template-version-stale", "required-item-unanswered", "unknown-item",
		"invalid-answer", "not-applicable-not-allowed", "invalid-associate-id", "template-version-gap",
	} {
		want = append(want, "slug:"+slug)
	}
	return append(want, "signon:existing", "signoff:already-ended", "take:ends-a-session", "defect:ends-a-session", "grant:ends-a-session", "revoke:ends-a-session",
		"licence:expired-ends-a-session", "sweep:ends-a-session", "grant:stale", "revoke:tombstone")
}

func missing(cov map[string]int) []string {
	var out []string
	for _, k := range wantedCoverage() {
		if cov[k] == 0 {
			out = append(out, k)
		}
	}
	return out
}

// TestPropServiceModelCoverage asserts the generator reaches what the model is for. A rare refusal can miss one
// round of 100 runs, so it takes up to twelve rounds before it calls a gap real.
func TestPropServiceModelCoverage(t *testing.T) {
	cov := map[string]int{}
	for round := 0; round < 12 && len(missing(cov)) > 0; round++ {
		rapid.Check(t, func(t *rapid.T) { runModel(t, cov) })
	}
	for _, k := range missing(cov) {
		t.Errorf("the model test never reached %s", k)
	}
}
