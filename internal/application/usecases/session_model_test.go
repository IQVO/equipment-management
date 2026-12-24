package usecases_test

import (
	"context"
	"slices"
	"strings"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// The session half of the reference: sessions, the licence copy, the feed and the site policy as plain values and
// plain rules, written from the design's tables, never from the domain's code.

type modelSession struct {
	unit      string // the unit by its key site/code
	site      string
	associate string
	station   string
	startedAt time.Time
	endedAt   time.Time
	reason    string // empty while active
}

func (s *modelSession) active() bool { return s.reason == "" }

type modelLicence struct {
	version     int64
	revoked     bool
	from, until time.Time // zero while revoked; until zero: no end
}

var associates = []string{"A-1", "A-2", "A-3"}

func (m *model) activeOn(unit string) *modelSession {
	for _, s := range m.sessions {
		if s.active() && s.unit == unit {
			return s
		}
	}
	return nil
}

func (m *model) activeOf(associate string) *modelSession {
	for _, s := range m.sessions {
		if s.active() && s.associate == associate {
			return s
		}
	}
	return nil
}

func (m *model) sessionByID(id string) *modelSession {
	for i, s := range m.sessions {
		if memory.SeqSessionID(i+1).String() == id {
			return s
		}
	}
	return nil
}

// licenceOf is the qualification a type's definition names: every checked definition of the pool names one.
func (m *model) licenceOf(typeCode string) string {
	if d := m.def(typeCode); d.requires && !d.invalid {
		return "licence-" + typeCode
	}
	return ""
}

// verdict is what the copy says about the associate's qualification now.
func (m *model) verdict(associate, qualification string) string {
	l := m.lic[associate+"|"+qualification]
	switch {
	case l == nil || l.revoked:
		return "MISSING"
	case l.from.After(m.now):
		return "NOT_YET_VALID"
	case !l.until.IsZero() && !l.until.After(m.now):
		return "EXPIRED"
	}
	return "VALID"
}

// end ends an active session at now for the reason and returns the unit it was on.
func (m *model) end(s *modelSession, reason string) *modelUnit {
	s.endedAt, s.reason = m.now, reason
	return m.units[s.unit]
}

var endEvents = []string{"SignedOff", "AvailabilityChanged"}

// leaveService is taking a unit out of service for a reason: the session of a unit in use ends first.
func (m *model) leaveService(u *modelUnit, reason string) outcome {
	events := []string{"AvailabilityChanged"}
	if u.status == "IN_USE" {
		m.end(m.activeOn(unitKey(u.site, u.code)), "UNIT_OUT_OF_SERVICE")
		events = endEvents
	}
	u.status, u.oos, u.hasPass, u.version = "OUT_OF_SERVICE", reason, false, u.version+1
	return outcome{events: events}
}

func (m *model) defect(site, code string) outcome {
	u := m.units[unitKey(site, code)]
	switch {
	case u == nil:
		return fail("not-found")
	case u.status != "IN_USE":
		return fail("illegal-transition")
	}
	return m.leaveService(u, "DEFECT_REPORTED")
}

// signOn is the design's table of refusals, in its order, then the sign-on itself. It returns the session the
// answer holds (new or existing) and whether it is new.
func (m *model) signOn(site, code, associate, station string) (outcome, *modelSession, bool) {
	u := m.units[unitKey(site, code)]
	pol := m.sites[site]
	if slug := m.signOnRefusal(u, pol, site, code, associate, station); slug != "" {
		return fail(slug), nil, false
	}
	if u != nil && u.status == "IN_USE" { // by this associate: their session is the answer
		return outcome{}, m.activeOn(unitKey(site, code)), false
	}
	s := &modelSession{unit: unitKey(site, code), site: site, associate: associate, station: station, startedAt: m.now}
	m.sessions = append(m.sessions, s)
	u.status, u.version = "IN_USE", u.version+1
	return outcome{events: []string{"SignedOn", "AvailabilityChanged"}}, s, true
}

// signOnRefusal is the slug of the first row of the design's table that holds, or "" when none does.
func (m *model) signOnRefusal(u *modelUnit, pol *modelSite, site, code, associate, station string) string {
	switch {
	case associate == "":
		return "invalid-associate-id"
	case station == "bad\tstation":
		return "invalid-station-id"
	case u == nil:
		return "not-found"
	}
	if u.status == "IN_USE" && m.activeOn(unitKey(site, code)).associate == associate {
		return "" // not a refusal: their session is the answer
	}
	if slug := unitStateRefusal(u, pol); slug != "" {
		return slug
	}
	if m.activeOf(associate) != nil {
		return "associate-already-signed-on"
	}
	if slug := m.licenceRefusal(u, pol, associate); slug != "" {
		return slug
	}
	fresh := u.hasPass && m.now.Before(u.passAt.Add(time.Duration(pol.hours)*time.Hour))
	if pol.gate && m.def(u.typeCode).requires && !fresh {
		return "inspection-required"
	}
	return ""
}

// unitStateRefusal is rows 1 to 4: what the unit's own status says.
func unitStateRefusal(u *modelUnit, pol *modelSite) string {
	switch {
	case u.status == "OUT_OF_SERVICE":
		return "unit-out-of-service"
	case u.status == "IN_USE":
		return "unit-in-use"
	case u.status == "CHARGING":
		return "unit-not-available"
	case u.status == "AWAITING_INSPECTION" && pol.gate:
		return "inspection-required"
	}
	return ""
}

// licenceRefusal is row 6: the site checks licences, the type names one and the copy does not say it is valid.
func (m *model) licenceRefusal(u *modelUnit, pol *modelSite, associate string) string {
	q := m.licenceOf(u.typeCode)
	if !pol.licence || q == "" {
		return ""
	}
	return map[string]string{"MISSING": "licence-missing", "EXPIRED": "licence-expired", "NOT_YET_VALID": "licence-not-yet-valid"}[m.verdict(associate, q)]
}

// endByID is the sign-off and the forced end: reasons first, then the session, then the end (or the answer that it
// ended already).
func (m *model) endByID(id, reason string, allowed []string) (outcome, *modelSession) {
	if !slices.Contains(allowed, reason) {
		return fail("invalid-reason-code"), nil
	}
	s := m.sessionByID(id)
	switch {
	case s == nil:
		return fail("not-found"), nil
	case !s.active():
		return outcome{}, s
	}
	u := m.end(s, reason)
	u.status, u.version = "AVAILABLE", u.version+1
	return outcome{events: endEvents}, s
}

func (m *model) changePolicy(site string, licence, gate bool, hours, cap int, expected int64) outcome {
	cur := m.sites[site]
	switch {
	case expected != cur.version:
		return fail("concurrent-update")
	case hours < 1 || hours > 24 || cap < 1 || cap > 24:
		return fail("invalid-policy")
	case licence && !cur.licence && !m.feedLive:
		return fail("licence-feed-not-live")
	case licence == cur.licence && gate == cur.gate && hours == cur.hours && cap == cur.cap:
		return outcome{}
	}
	cur.licence, cur.gate, cur.hours, cur.cap, cur.version = licence, gate, hours, cap, cur.version+1
	return outcome{}
}

// applyLicence is the copy's rule: the highest version wins and an equal or lower one is ignored. It returns the
// outcome and the session the change ended, if any.
func (m *model) applyLicence(associate, qualification string, version int64, revoked bool, from, until time.Time) (string, string, *modelSession) {
	key := associate + "|" + qualification
	cur := m.lic[key]
	if cur != nil && version <= cur.version {
		return "STALE_IGNORED", "", nil
	}
	next := &modelLicence{version: version, revoked: revoked}
	if !revoked {
		next.from, next.until = from, until
	}
	m.lic[key] = next
	m.feedLive = true
	outcomeName := "APPLIED"
	if cur == nil && revoked {
		outcomeName = "TOMBSTONED"
	}
	s := m.activeOf(associate)
	if s == nil || m.licenceOf(m.units[s.unit].typeCode) != qualification || !m.sites[s.site].licence {
		return outcomeName, "", nil
	}
	switch m.verdict(associate, qualification) {
	case "EXPIRED":
		u := m.end(s, "LICENCE_EXPIRED")
		u.status, u.version = "AVAILABLE", u.version+1
	case "MISSING", "NOT_YET_VALID":
		u := m.end(s, "LICENCE_REVOKED")
		u.status, u.version = "AVAILABLE", u.version+1
	default:
		return outcomeName, "", nil
	}
	return outcomeName, memory.SeqSessionID(slices.Index(m.sessions, s) + 1).String(), s
}

// sweep ends the sessions due at their site's cap: sites ascending, oldest first, at most budget candidates.
func (m *model) sweep(limit int) (outcome, int) {
	if limit < 0 || limit > 500 {
		return fail("invalid-query"), 0
	}
	budget := limit
	if budget == 0 {
		budget = 100
	}
	var sites []string
	for _, s := range m.sessions {
		if s.active() && !slices.Contains(sites, s.site) {
			sites = append(sites, s.site)
		}
	}
	slices.Sort(sites)
	var events []string
	ended := 0
	for _, site := range sites {
		if budget == 0 {
			break
		}
		var cands []*modelSession
		for _, s := range m.sessions {
			if s.active() && s.site == site && !s.startedAt.After(m.now.Add(-time.Duration(m.sites[site].cap)*time.Hour)) {
				cands = append(cands, s)
			}
		}
		if len(cands) > budget {
			cands = cands[:budget]
		}
		budget -= len(cands)
		for _, s := range cands {
			u := m.end(s, "SESSION_EXPIRED")
			u.status, u.version = "AVAILABLE", u.version+1
			events = append(events, endEvents...)
			ended++
		}
	}
	return outcome{events: events}, ended
}

// ---- the harness ----------------------------------------------------------------------------------------------

func (r *modelRun) stepSessions(op string) {
	switch op {
	case "signon":
		r.doSignOn()
	case "signoff", "force":
		r.doEnd(op)
	case "defect":
		site, code := r.pickUnit()
		before := r.m.units[unitKey(site, code)]
		ended := before != nil && before.status == "IN_USE"
		_, err := r.f.svc.ReportDefect(context.Background(), site, code)
		r.check(op, err, r.m.defect(site, code))
		if ended && err == nil {
			r.cov["defect:ends-a-session"]++
		}
	case "policy":
		r.doPolicy()
	case "grant", "revoke":
		r.doLicence(op)
	case "sweep":
		limit := rapid.SampledFrom([]int{0, 0, 1, 2, -1, 501}).Draw(r.t, "sweepLimit")
		want, ended := r.m.sweep(limit)
		got, err := r.f.svc.SweepSessions(context.Background(), limit)
		r.check(op, err, want)
		if err == nil && (got.Ended != ended || got.Failed != 0) {
			r.t.Fatalf("sweep ended %d (failed %d), the reference says %d", got.Ended, got.Failed, ended)
		}
		if ended > 0 {
			r.cov["sweep:ends-a-session"]++
		}
	}
}

func (r *modelRun) doSignOn() {
	site, code := r.pickUnit()
	associate := rapid.SampledFrom([]string{"", "A-1", "A-1", "A-1", "A-2", "A-2", "A-3", "A-3"}).Draw(r.t, "associate")
	station := rapid.SampledFrom([]string{"", "", "PACK-04", "bad\tstation"}).Draw(r.t, "station")
	if rapid.IntRange(0, 9).Draw(r.t, "unknownUnit") == 0 {
		code = "U9"
	}
	want, sess, created := r.m.signOn(site, code, associate, station)
	got, err := r.f.svc.SignOn(context.Background(), usecases.SignOnInput{Site: site, UnitCode: code, AssociateID: associate, StationID: station})
	r.check("signon", err, want)
	if err != nil {
		return
	}
	if got.Created != created {
		r.t.Fatalf("sign-on created = %v, the reference says %v", got.Created, created)
	}
	if !created {
		r.cov["signon:existing"]++
	}
	r.sameSession("sign-on", got.Session.ID, got.Session.Status, got.Session.EndedReason, sess)
}

func (r *modelRun) doEnd(op string) {
	ids := []string{"nope", memory.SeqSessionID(99).String()}
	for i := range r.m.sessions {
		ids = append(ids, memory.SeqSessionID(i+1).String(), memory.SeqSessionID(i+1).String())
	}
	id := rapid.SampledFrom(ids).Draw(r.t, "sessionID")
	person := []string{"", "OPERATOR", "SUPERVISOR"}
	system := []string{"SESSION_EXPIRED", "LICENCE_REVOKED", "LICENCE_EXPIRED"}
	pool := append(append([]string{}, person...), "UNIT_OUT_OF_SERVICE", "BOGUS")
	allowed := []string{"OPERATOR", "SUPERVISOR"}
	if op == "force" {
		pool, allowed = append(append([]string{}, system...), "OPERATOR", "BOGUS"), system
	}
	reason := rapid.SampledFrom(pool).Draw(r.t, "reason")
	effective := reason
	if op == "signoff" && reason == "" {
		effective = "OPERATOR"
	}
	var was *modelSession
	if was = r.m.sessionByID(id); was != nil && !was.active() {
		r.cov["signoff:already-ended"]++
	}
	want, sess := r.m.endByID(id, effective, allowed)
	var err error
	var view struct{ id, status, reason string }
	if op == "signoff" {
		v, e := r.f.svc.SignOff(context.Background(), id, reason)
		view.id, view.status, view.reason, err = v.ID, v.Status, v.EndedReason, e
	} else {
		v, e := r.f.svc.EndSession(context.Background(), id, reason)
		view.id, view.status, view.reason, err = v.ID, v.Status, v.EndedReason, e
	}
	r.check(op, err, want)
	if err == nil {
		r.sameSession(op, view.id, view.status, view.reason, sess)
	}
}

// sameSession checks the answer's id, status and reason against the reference session.
func (r *modelRun) sameSession(what, id, status, reason string, want *modelSession) {
	r.t.Helper()
	wantStatus := "ENDED"
	if want.active() {
		wantStatus = "ACTIVE"
	}
	if id != memory.SeqSessionID(slices.Index(r.m.sessions, want)+1).String() || status != wantStatus || reason != want.reason {
		r.t.Fatalf("%s answered session %s %s %q; the reference says %s %s %q", what, id, status, reason, memory.SeqSessionID(slices.Index(r.m.sessions, want)+1), wantStatus, want.reason)
	}
}

func (r *modelRun) doPolicy() {
	site := r.pickSite()
	cur := r.m.sites[site]
	licence, gate := rapid.Bool().Draw(r.t, "licenceCheck"), rapid.Bool().Draw(r.t, "gate")
	hours := rapid.SampledFrom([]int{0, 4, 8, 24, 25}).Draw(r.t, "hours")
	cap := rapid.SampledFrom([]int{0, 1, 2, 3, 12, 24, 25}).Draw(r.t, "cap")
	if rapid.IntRange(0, 2).Draw(r.t, "sane") > 0 {
		hours, cap = rapid.SampledFrom([]int{4, 8, 24}).Draw(r.t, "saneHours"), rapid.SampledFrom([]int{1, 2, 3, 12}).Draw(r.t, "saneCap")
	}
	expected := cur.version
	if rapid.IntRange(0, 5).Draw(r.t, "staleVersion") == 0 {
		expected += 3
	}
	want := r.m.changePolicy(site, licence, gate, hours, cap, expected)
	_, err := r.f.svc.ChangeSitePolicy(context.Background(), usecases.ChangePolicyInput{
		Site: site, LicenceCheck: licence, PreUseGate: gate, InspectionValidityHours: hours, SessionMaxHours: cap, ExpectedVersion: expected,
	})
	r.check("policy", err, want)
}

func (r *modelRun) doLicence(op string) {
	who := rapid.SampledFrom(associates).Draw(r.t, "licenceAssociate")
	q := rapid.SampledFrom([]string{"licence-truck", "licence-truck", "forklift"}).Draw(r.t, "qualification")
	if on := r.signedOnAssociates(); len(on) > 0 && rapid.Bool().Draw(r.t, "aimAtASession") {
		who, q = rapid.SampledFrom(on).Draw(r.t, "signedOn"), "licence-truck"
	}
	version := int64(rapid.IntRange(0, 5).Draw(r.t, "licenceVersion"))
	if cur := r.m.lic[who+"|"+q]; rapid.IntRange(0, 3).Draw(r.t, "newer") > 0 {
		version = 1
		if cur != nil {
			version = cur.version + 1
		}
	}
	from := r.m.now.Add(time.Duration(rapid.SampledFrom([]int{-180, -60, -60, 60}).Draw(r.t, "fromMinutes")) * time.Minute)
	var until time.Time
	if length := rapid.SampledFrom([]int{0, 0, 60, 120, 240, -60}).Draw(r.t, "lengthMinutes"); length != 0 {
		until = from.Add(time.Duration(length) * time.Minute)
	}
	if q == "licence-truck" && op == "grant" && rapid.IntRange(0, 3).Draw(r.t, "runsOut") == 0 {
		from, until = r.m.now.Add(-3*time.Hour), r.m.now.Add(-time.Hour)
	}
	r.applyLicence(op, who, q, version, from, until)
}

// signedOnAssociates are the associates the reference has an active session for.
func (r *modelRun) signedOnAssociates() []string {
	var out []string
	for _, s := range r.m.sessions {
		if s.active() {
			out = append(out, s.associate)
		}
	}
	return out
}

// applyLicence applies the event to the service and to the reference and compares the answers.
func (r *modelRun) applyLicence(op, who, q string, version int64, from, until time.Time) {
	var name, endedID string
	var want outcome
	valid := version >= 1 && (op == "revoke" || (!until.IsZero() && until.After(from)) || until.IsZero())
	var ended *modelSession
	if valid {
		name, endedID, ended = r.m.applyLicence(who, q, version, op == "revoke", from, until)
		if ended != nil {
			want.events = endEvents
		}
	} else {
		want = fail("invalid-licence-event")
	}
	var got struct{ outcome, ended string }
	var err error
	if op == "grant" {
		v, e := r.f.svc.ApplyLicenceGrant(context.Background(), usecases.GrantInput{AssociateID: who, Qualification: q, ValidFrom: from, ValidUntil: until, Version: version})
		got.outcome, got.ended, err = v.Outcome, v.EndedSessionID, e
	} else {
		v, e := r.f.svc.ApplyLicenceRevoke(context.Background(), usecases.RevokeInput{AssociateID: who, Qualification: q, At: r.m.now, Version: version})
		got.outcome, got.ended, err = v.Outcome, v.EndedSessionID, e
	}
	r.check(op, err, want)
	if err != nil {
		return
	}
	if got.outcome != name || got.ended != endedID {
		r.t.Fatalf("%s: outcome %s ended %q; the reference says %s ended %q", op, got.outcome, got.ended, name, endedID)
	}
	switch name {
	case "STALE_IGNORED":
		r.cov[op+":stale"]++
	case "TOMBSTONED":
		r.cov["revoke:tombstone"]++
	}
	if ended != nil {
		r.cov[op+":ends-a-session"]++
		if ended.reason == "LICENCE_EXPIRED" {
			r.cov["licence:expired-ends-a-session"]++
		}
	}
}

// seedLicences makes a licensed world: the feed delivers, WH1 checks licences and A-1 holds the truck licence, A-2
// holds one that has ended, A-3 none. Every command is checked like any other.
func (r *modelRun) seedLicences() {
	r.applyLicence("grant", "A-1", "licence-truck", 1, r.m.now.Add(-time.Hour), time.Time{})
	r.applyLicence("grant", "A-2", "licence-truck", 1, r.m.now.Add(-3*time.Hour), r.m.now.Add(-time.Hour))
	r.applyLicence("grant", "A-3", "licence-truck", 1, r.m.now.Add(60*time.Hour), time.Time{})
	want := r.m.changePolicy("WH1", true, false, 8, 12, 0)
	_, err := r.f.svc.ChangeSitePolicy(context.Background(), usecases.ChangePolicyInput{Site: "WH1", LicenceCheck: true, InspectionValidityHours: 8, SessionMaxHours: 12})
	r.check("policy", err, want)
	if rapid.Bool().Draw(r.t, "signedOnAtTheStart") {
		wantOn, _, _ := r.m.signOn("WH1", "U1", "A-1", "")
		_, err := r.f.svc.SignOn(context.Background(), usecases.SignOnInput{Site: "WH1", UnitCode: "U1", AssociateID: "A-1"})
		r.check("signon", err, wantOn)
	}
}

// compareSessions checks every session, the lists, the active-by-unit answer, the policies, the licence copy and the
// feed against the reference.
func (r *modelRun) compareSessions() {
	ctx := context.Background()
	for i, s := range r.m.sessions {
		r.compareSession(memory.SeqSessionID(i+1).String(), s)
	}
	for _, site := range []string{"WH1", "WH2"} {
		r.compareSite(site)
	}
	for key, mu := range r.m.units {
		r.compareActiveOn(key, mu)
	}
	for key, l := range r.m.lic {
		associate, q, _ := strings.Cut(key, "|")
		got, err := r.f.store.Licences().Get(ctx, shared.AssociateID(associate), shared.QualificationName(q))
		if err != nil || int64(got.Version()) != l.version || got.Revoked() != l.revoked {
			r.t.Fatalf("licence %s = %+v, %v; the reference says %+v", key, got, err, l)
		}
	}
	if _, live, _ := r.f.store.Feed().LastAppliedAt(ctx); live != r.m.feedLive {
		r.t.Fatalf("the feed is live = %v, the reference says %v", live, r.m.feedLive)
	}
}

func (r *modelRun) compareSession(id string, s *modelSession) {
	got, err := r.f.svc.GetSession(context.Background(), id)
	if err != nil {
		r.t.Fatalf("session %s: %v", id, err)
	}
	status, version := "ACTIVE", int64(1)
	if !s.active() {
		status, version = "ENDED", 2
	}
	code := s.unit[strings.IndexByte(s.unit, '/')+1:]
	if got.Status != status || got.Version != version || got.EndedReason != s.reason || got.AssociateID != s.associate || got.StationID != s.station ||
		got.UnitCode != code || got.Site != s.site || !got.StartedAt.Equal(s.startedAt) || (got.EndedAt != nil) != !s.active() ||
		(got.EndedAt != nil && !got.EndedAt.Equal(s.endedAt)) {
		r.t.Fatalf("session %s = %+v; the reference says %+v", id, got, s)
	}
}

// compareActiveOn checks that a session is active exactly while its unit is in use, and that it is the right one.
func (r *modelRun) compareActiveOn(key string, mu *modelUnit) {
	got, err := r.f.svc.GetActiveSessionForUnit(context.Background(), mu.site, mu.code)
	on := r.m.activeOn(key)
	switch {
	case on == nil && slug(err) != "no-active-session":
		r.t.Fatalf("GetActiveSessionForUnit(%s) = %+v, %v; the reference says none", key, got, err)
	case on != nil && (err != nil || got.AssociateID != on.associate):
		r.t.Fatalf("GetActiveSessionForUnit(%s) = %+v, %v; the reference says %s", key, got, err, on.associate)
	}
	if (mu.status == "IN_USE") != (on != nil) {
		r.t.Fatalf("unit %s is %s with an active session %v: a session is active exactly while its unit is in use", key, mu.status, on != nil)
	}
}

func (r *modelRun) compareSite(site string) {
	ctx := context.Background()
	ms := r.m.sites[site]
	pol, err := r.f.svc.GetSitePolicy(ctx, site)
	if err != nil || pol.LicenceCheck != ms.licence || pol.PreUseGate != ms.gate || pol.InspectionValidityHours != ms.hours || pol.SessionMaxHours != ms.cap || pol.Version != ms.version {
		r.t.Fatalf("policy of %s = %+v, %v; the reference says %+v", site, pol, err, ms)
	}
	for status, active := range map[string]bool{"ACTIVE": true, "ENDED": false} {
		want := 0
		for _, s := range r.m.sessions {
			if s.site == site && s.active() == active {
				want++
			}
		}
		r.compareCount(usecases.ListSessionsQuery{Site: site, Status: status}, want)
	}
	for _, who := range associates {
		want := 0
		if s := r.m.activeOf(who); s != nil && s.site == site {
			want = 1
		}
		r.compareCount(usecases.ListSessionsQuery{Site: site, Status: "ACTIVE", AssociateID: who}, want)
	}
}

func (r *modelRun) compareCount(q usecases.ListSessionsQuery, want int) {
	r.t.Helper()
	if page, err := r.f.svc.ListSessions(context.Background(), q); err != nil || len(page.Items) != want {
		r.t.Fatalf("ListSessions(%+v) = %d items, %v; the reference says %d", q, len(page.Items), err, want)
	}
}
