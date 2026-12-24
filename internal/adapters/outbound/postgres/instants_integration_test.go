//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// Every instant the adapter hands out is in UTC, whatever zone the process runs in (the tests run in a zone 5h30m
// east, and pgx reads a timestamptz in the process's zone), and keeps the microseconds the column holds: an instant
// with nanoseconds comes back truncated to the microsecond. The system clock of the binary must hand out whole
// microseconds, so an aggregate and its stored copy never differ.
func TestEveryInstantComesBackInUTCAtMicrosecondPrecision(t *testing.T) {
	w := newWorld(t)
	w.seed()
	ctx := context.Background()
	local := t0.Add(14*time.Hour + 123456789*time.Nanosecond).In(processZone)
	want := local.UTC().Truncate(time.Microsecond)
	w.clock.Set(local)
	check := func(what string, got time.Time) {
		t.Helper()
		if got.Location() != time.UTC || !got.Equal(want) {
			t.Fatalf("%s = %v (%v), want %v in UTC", what, got, got.Location(), want)
		}
	}

	_, err := w.svc.SubmitInspection(ctx, usecases.SubmitInspectionInput{Site: siteWH1, UnitCode: "RT-01", AssociateID: "A-2", TemplateVersion: 1, Answers: map[string]string{"horn": "OK", "brakes": "OK"}})
	w.must(err)
	_, err = w.svc.TakeUnitOutOfService(ctx, siteWH1, "CT-01", "REPAIR")
	w.must(err)
	_, err = w.svc.SignOff(ctx, memory.SeqSessionID(1).String(), "OPERATOR")
	w.must(err)
	_, err = w.svc.PublishTemplate(ctx, usecases.TemplateInput{ID: "pre-use", Version: 2, Title: "Pre-use check", Items: []usecases.ItemInput{{Code: "horn", Text: "The horn sounds", Required: true}}})
	w.must(err)
	_, err = w.svc.ApplyLicenceGrant(ctx, usecases.GrantInput{AssociateID: "A-9", Qualification: "reach-truck", ValidFrom: local, ValidUntil: local.Add(time.Hour), Version: 1})
	w.must(err)

	units := postgres.NewUnitRepo(w.pool)
	rt01, err := units.GetByKey(ctx, siteWH1, "RT-01")
	w.must(err)
	pass, _ := rt01.LastPassAt()
	check("the last pass", pass)
	ct01, err := units.GetByKey(ctx, siteWH1, "CT-01")
	w.must(err)
	oos, _ := ct01.OutOfService()
	check("the instant a unit left service", oos.Since)

	sessions := postgres.NewSessionRepo(w.pool)
	ended, err := sessions.Get(ctx, memory.SeqSessionID(1))
	w.must(err)
	endedAt, _ := ended.EndedAt()
	check("the end of a session", endedAt)
	if got := ended.StartedAt(); got.Location() != time.UTC || !got.Equal(t0) {
		t.Fatalf("the start of the session = %v (%v), want %v in UTC", got, got.Location(), t0)
	}

	list, err := postgres.NewInspectionRepo(w.pool).ListByUnit(ctx, repository.InspectionFilter{UnitID: rt01.ID(), Limit: 10})
	w.must(err)
	if len(list) != 1 {
		t.Fatalf("%d inspections, want 1", len(list))
	}
	check("the recording of an inspection", list[0].RecordedAt())

	tpl, err := postgres.NewTemplateRepo(w.pool).Get(ctx, "pre-use", 2)
	w.must(err)
	check("the publication of a template", tpl.PublishedAt())

	lic, err := postgres.NewLicenceRepo(w.pool).Get(ctx, "A-9", "reach-truck")
	w.must(err)
	check("the start of a licence", lic.ValidFrom())
	if until, _ := lic.ValidUntil(); until.Location() != time.UTC || !until.Equal(want.Add(time.Hour)) {
		t.Fatalf("the end of a licence = %v (%v)", until, until.Location())
	}

	feed, ok, err := postgres.NewLicenceFeed(w.pool).LastAppliedAt(ctx)
	if err != nil || !ok {
		t.Fatalf("LastAppliedAt = %v, %v, %v", feed, ok, err)
	}
	check("the last time the feed applied an event", feed)
}
