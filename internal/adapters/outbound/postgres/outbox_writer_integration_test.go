//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// outboxService is the real use cases over the real adapters of a fresh database, with the outbox writer as the sink
// (or the wrapper of it a test passes), the way cmd/api wires them.
func outboxService(t *testing.T, pool *pgxpool.Pool, wrap func(ports.EventSink) ports.EventSink) *usecases.Service {
	t.Helper()
	var sink ports.EventSink = postgres.NewOutboxWriter(pool, events.Encoder{})
	if wrap != nil {
		sink = wrap(sink)
	}
	return usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: watched(t, pool),
		Clock: system.Clock{}, Ids: system.NewIDGenerator(), Events: sink,
	})
}

// fixedInstant is when the events these tests build by hand occurred.
var fixedInstant = time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

type outboxRow struct {
	ID        int64
	EventID   string
	Topic     string
	EventType string
	Key       string
	Value     string
	Headers   string
}

func outboxRows(t *testing.T, pool *pgxpool.Pool) []outboxRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT id, event_id, topic, event_type, convert_from(key, 'UTF8'), convert_from(value, 'UTF8'), headers::text FROM outbox_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.ID, &r.EventID, &r.Topic, &r.EventType, &r.Key, &r.Value, &r.Headers); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func eventTypes(rows []outboxRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.EventType)
	}
	return out
}

func defineScanner(t *testing.T, svc *usecases.Service) {
	t.Helper()
	if _, err := svc.DefineType(context.Background(), usecases.TypeInput{Code: "scanner", Name: "Handheld scanner", Class: "DEVICE"}); err != nil {
		t.Fatal(err)
	}
}

// A command's aggregate rows and its events commit together: the use case writes the type and the writer writes its
// message in the same transaction, so one is never without the other.
func TestTheOutboxRowCommitsWithTheAggregateRow(t *testing.T) {
	pool := newLeakSafePool(t)
	svc := outboxService(t, pool, nil)
	defineScanner(t, svc)
	if _, err := svc.RegisterUnit(context.Background(), "WH1", "SC-01", "scanner"); err != nil {
		t.Fatal(err)
	}
	rows := outboxRows(t, pool)
	want := []string{
		"com.warehouse.wms.equipment-management.equipmenttype.EquipmentTypeDefined",
		"com.warehouse.wms.equipment-management.equipmentunit.EquipmentUnitRegistered",
	}
	if got := eventTypes(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("outbox types = %v, want %v", got, want)
	}
	if rows[0].Topic != events.TopicEvents || rows[0].Key != "scanner" || rows[0].EventID == "" || rows[0].ID >= rows[1].ID {
		t.Fatalf("rows = %+v: the topic, the key (the type code) and the ids in order", rows)
	}
	if rows[0].EventID == rows[1].EventID {
		t.Fatalf("two events share the id %s", rows[0].EventID)
	}
	if n := pgCount(t, pool, `SELECT count(*) FROM equipment_units`); n != 1 {
		t.Fatalf("units = %d", n)
	}
}

func pgCount(t *testing.T, pool *pgxpool.Pool, sql string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// failingAfter appends through the real writer and then fails, the way a later step of the unit of work can: the
// outbox rows already written must die with the unit.
type failingAfter struct{ inner ports.EventSink }

var errAfterAppend = errors.New("a later step failed")

func (f failingAfter) Append(ctx context.Context, evs ...ports.Event) error {
	if err := f.inner.Append(ctx, evs...); err != nil {
		return err
	}
	return errAfterAppend
}

// A rollback leaves no outbox row and no aggregate row: the write of the message is part of the unit and not a side
// effect after it.
func TestARollbackLeavesNoOutboxRow(t *testing.T) {
	pool := newLeakSafePool(t)
	svc := outboxService(t, pool, func(s ports.EventSink) ports.EventSink { return failingAfter{inner: s} })
	_, err := svc.DefineType(context.Background(), usecases.TypeInput{Code: "scanner", Name: "Handheld scanner", Class: "DEVICE"})
	if !errors.Is(err, errAfterAppend) {
		t.Fatalf("DefineType = %v, want the later failure", err)
	}
	if n, m := pgCount(t, pool, `SELECT count(*) FROM outbox_events`), pgCount(t, pool, `SELECT count(*) FROM equipment_types`); n != 0 || m != 0 {
		t.Fatalf("outbox rows %d, types %d: a rolled-back unit leaves neither", n, m)
	}
}

// A panic after the writer ran rolls the unit back as well: no outbox row survives it.
func TestAPanicLeavesNoOutboxRow(t *testing.T) {
	pool := newLeakSafePool(t)
	w := postgres.NewOutboxWriter(pool, events.Encoder{})
	uow := watched(t, pool)
	func() {
		defer func() { _ = recover() }()
		_ = uow.Do(context.Background(), func(ctx context.Context) error {
			if err := w.Append(ctx, equipment.UnitRegistered{
				UnitID: "0194f3c2-7b1a-7c3e-8a5d-000000000001", Site: "WH1", UnitCode: "RT-01", TypeCode: "scanner", Status: equipment.StatusAvailable, Version: 1, OccurredAt: fixedInstant,
			}); err != nil {
				t.Fatal(err)
			}
			panic("the unit of work panics after the writer")
		})
	}()
	if n := pgCount(t, pool, `SELECT count(*) FROM outbox_events`); n != 0 {
		t.Fatalf("outbox rows = %d after a panic, want none", n)
	}
}

type alien struct{}

func (alien) EventName() string { return "Alien" }

// An event that cannot be encoded fails the unit of work and writes nothing: the failure is loud, a message is never
// skipped. The events encoded before the bad one in the same call are not written either.
func TestAnEncodeFailureFailsTheUnitAndWritesNothing(t *testing.T) {
	pool := newLeakSafePool(t)
	w := postgres.NewOutboxWriter(pool, events.Encoder{})
	good := equipment.UnitRegistered{
		UnitID: "0194f3c2-7b1a-7c3e-8a5d-000000000001", Site: "WH1", UnitCode: "RT-01", TypeCode: "scanner", Status: equipment.StatusAvailable, Version: 1, OccurredAt: fixedInstant,
	}
	err := watched(t, pool).Do(context.Background(), func(ctx context.Context) error { return w.Append(ctx, good, alien{}) })
	if !errors.Is(err, events.ErrNoEncoder) {
		t.Fatalf("the unit = %v, want ErrNoEncoder", err)
	}
	if n := pgCount(t, pool, `SELECT count(*) FROM outbox_events`); n != 0 {
		t.Fatalf("outbox rows = %d, want none: the whole call fails", n)
	}
	// Through a use case: a sink that cannot encode what the command raised fails the command and keeps its rows out.
	svc := outboxService(t, pool, func(ports.EventSink) ports.EventSink { return w2(w, alien{}) })
	if _, err := svc.DefineType(context.Background(), usecases.TypeInput{Code: "scanner", Name: "Handheld scanner", Class: "DEVICE"}); !errors.Is(err, events.ErrNoEncoder) {
		t.Fatalf("DefineType = %v, want ErrNoEncoder", err)
	}
	if n, m := pgCount(t, pool, `SELECT count(*) FROM outbox_events`), pgCount(t, pool, `SELECT count(*) FROM equipment_types`); n != 0 || m != 0 {
		t.Fatalf("outbox rows %d, types %d after an encode failure", n, m)
	}
}

// addAlien appends one event nobody can encode after the events of the command.
type addAlien struct {
	inner ports.EventSink
	extra ports.Event
}

func w2(inner ports.EventSink, extra ports.Event) addAlien {
	return addAlien{inner: inner, extra: extra}
}

func (a addAlien) Append(ctx context.Context, evs ...ports.Event) error {
	return a.inner.Append(ctx, append(append([]ports.Event(nil), evs...), a.extra)...)
}

// Called with no transaction in the context, a batch is still written whole or not at all, in one transaction of the
// writer's own.
func TestABatchWithoutAUnitOfWorkIsAtomic(t *testing.T) {
	pool := newLeakSafePool(t)
	w := postgres.NewOutboxWriter(pool, events.Encoder{})
	good := equipment.UnitRegistered{
		UnitID: "0194f3c2-7b1a-7c3e-8a5d-000000000001", Site: "WH1", UnitCode: "RT-01", TypeCode: "scanner", Status: equipment.StatusAvailable, Version: 1, OccurredAt: fixedInstant,
	}
	if err := w.Append(context.Background(), good, alien{}); !errors.Is(err, events.ErrNoEncoder) {
		t.Fatalf("Append = %v", err)
	}
	if n := pgCount(t, pool, `SELECT count(*) FROM outbox_events`); n != 0 {
		t.Fatalf("outbox rows = %d", n)
	}
	if err := w.Append(context.Background(), good, good); err != nil {
		t.Fatal(err)
	}
	if n := pgCount(t, pool, `SELECT count(*) FROM outbox_events`); n != 2 {
		t.Fatalf("outbox rows = %d, want the two of the batch", n)
	}
	if err := w.Append(context.Background()); err != nil {
		t.Fatalf("an empty batch is no work and no error: %v", err)
	}
}

// The trace of the request that raised the event is stored with the row, so the consumer's span parents onto the
// request and not onto the relay.
func TestTheTraceContextOfTheRequestIsStoredWithTheRow(t *testing.T) {
	prev := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(prev) })
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid, TraceFlags: trace.FlagsSampled}))
	pool := newLeakSafePool(t)
	svc := outboxService(t, pool, nil)
	if _, err := svc.DefineType(ctx, usecases.TypeInput{Code: "scanner", Name: "Handheld scanner", Class: "DEVICE"}); err != nil {
		t.Fatal(err)
	}
	rows := outboxRows(t, pool)
	want := `[{"key": "content-type", "value": "application/cloudevents+json; charset=UTF-8"}, {"key": "traceparent", "value": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}]`
	if len(rows) != 1 || rows[0].Headers != want {
		t.Fatalf("headers = %v, want %s", rows, want)
	}
}

// A sign-on over the real use cases writes its two events in the order the use case raises them, at the same unit
// version, keyed by the unit.
func TestASignOnWritesItsTwoEventsInOrderAtTheSameVersion(t *testing.T) {
	pool := newLeakSafePool(t)
	svc := outboxService(t, pool, nil)
	ctx := context.Background()
	defineScanner(t, svc)
	if _, err := svc.RegisterUnit(ctx, "WH1", "SC-01", "scanner"); err != nil {
		t.Fatal(err)
	}
	before := len(outboxRows(t, pool))
	if _, err := svc.SignOn(ctx, usecases.SignOnInput{Site: "WH1", UnitCode: "SC-01", AssociateID: "A-100"}); err != nil {
		t.Fatal(err)
	}
	rows := outboxRows(t, pool)[before:]
	want := []string{
		"com.warehouse.wms.equipment-management.session.EquipmentSignedOn",
		"com.warehouse.wms.equipment-management.equipmentunit.EquipmentAvailabilityChanged",
	}
	if got := eventTypes(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("types = %v, want %v", got, want)
	}
	if rows[0].Key != rows[1].Key || rows[0].ID >= rows[1].ID {
		t.Fatalf("rows = %+v: one key, the sign-on first", rows)
	}
	u, err := svc.GetUnit(ctx, "WH1", "SC-01")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if want := fmt.Sprintf(`"version":%d`, u.Version); !strings.Contains(r.Value, want) {
			t.Fatalf("%s lacks %s: %s", r.EventType, want, r.Value)
		}
	}
	if shared.UnitID(rows[0].Key) != shared.UnitID(u.ID) {
		t.Fatalf("key %q is not the unit id %q", rows[0].Key, u.ID)
	}
}
