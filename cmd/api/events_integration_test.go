//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/equipment-management/internal/testing/kafkatest"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

const eventsTopic = "warehouse.equipment-management.events"

// onTopic is one message of the topic, decoded only through the CloudEvents helper.
type onTopic struct {
	ID      string
	Type    string
	Key     string
	Subject string
	Data    map[string]any
	Headers map[string]string
}

func (s onTopic) name() string { return s.Type[strings.LastIndex(s.Type, ".")+1:] }

// topicFor reads the whole topic and returns the messages keyed by key, in the order they sit on the partition.
func topicFor(t *testing.T, key string) []onTopic {
	t.Helper()
	var out []onTopic
	for _, p := range kafkatest.ReadAll(t, eventsTopic, 1, 30*time.Second) {
		if p.Key != key {
			continue
		}
		e, err := cloudevents.Decode(p.Value)
		if err != nil {
			t.Fatalf("a message of the topic is not a CloudEvent: %v\n%s", err, p.Value)
		}
		var data map[string]any
		if err := json.Unmarshal(e.Data(), &data); err != nil {
			t.Fatal(err)
		}
		out = append(out, onTopic{ID: e.ID(), Type: e.Type(), Key: p.Key, Subject: e.Subject(), Data: data, Headers: p.Headers})
	}
	return out
}

// waitForMessages polls the topic until the key has at least n messages and returns them.
func waitForMessages(t *testing.T, key string, n int) []onTopic {
	t.Helper()
	var got []onTopic
	waitFor(t, 60*time.Second, fmt.Sprintf("%d messages keyed %s on the topic", n, key), func() bool {
		got = topicFor(t, key)
		return len(got) >= n
	})
	return got
}

func (b *booted) pool(dsn string) *pgxpool.Pool { return pgtest.Open(b.t, dsn) }

func countRows(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// unitIDOf reads the id of a unit over HTTP.
func (b *booted) unitIDOf(code string) string {
	b.t.Helper()
	_, _, body := b.call("GET", "/sites/WH1/equipment-units/"+code, "", "")
	id, _ := asMap(b.t, body)["unit_id"].(string)
	if id == "" {
		b.t.Fatalf("no unit_id in %s", body)
	}
	return id
}

// defineAndRegister defines the pallet jack type (once) and registers the unit.
func (b *booted) defineAndRegister(code string) {
	b.t.Helper()
	b.call("POST", "/equipment-types", "def-jack", jackBody) // 201 the first time, the same answer after
	if status, _, body := b.call("POST", "/sites/WH1/equipment-units", "reg-"+code, `{"unit_code":"`+code+`","type_code":"pallet-jack"}`); status != 201 {
		b.t.Fatalf("register %s = %d %s", code, status, body)
	}
}

func (b *booted) signOn(code, associate string) string {
	b.t.Helper()
	status, _, body := b.call("POST", "/sites/WH1/equipment-units/"+code+"/sessions", "signon-"+code, `{"associate_id":"`+associate+`"}`)
	if status != 201 {
		b.t.Fatalf("sign-on to %s = %d %s", code, status, body)
	}
	id, _ := asMap(b.t, body)["session_id"].(string)
	return id
}

// A sign-on over REST publishes EquipmentSignedOn and then EquipmentAvailabilityChanged(IN_USE), at the same version, in
// that order on the unit's key, each a valid CloudEvent with the content type header; the ids are the ones the outbox
// rows hold. A site with no policy publishes exactly those two events after the registration, and nothing else.
func TestASignOnPublishesTheTwoEventsInOrderOnTheKeyAtOneVersion(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	b := boot(t, dsn, nil)
	b.defineAndRegister("PJ-01")
	b.signOn("PJ-01", "A-1")
	unit := b.unitIDOf("PJ-01")
	waitForMessages(t, unit, 3)
	time.Sleep(2 * time.Second) // what is asserted is an absence: nothing else follows
	got := topicFor(t, unit)
	names := []string{}
	for _, m := range got {
		names = append(names, m.name())
	}
	if want := "EquipmentUnitRegistered,EquipmentSignedOn,EquipmentAvailabilityChanged"; strings.Join(names, ",") != want {
		t.Fatalf("messages keyed by the unit = %v, want %s and nothing else", names, want)
	}
	on, changed := got[1], got[2]
	if on.Data["unit_status"] != "IN_USE" || changed.Data["status"] != "IN_USE" || changed.Data["previous_status"] != "AVAILABLE" {
		t.Fatalf("sign-on %v, change %v", on.Data, changed.Data)
	}
	if on.Data["version"] != changed.Data["version"] || on.Data["version"].(float64) <= got[0].Data["version"].(float64) {
		t.Fatalf("versions: registered %v, signed on %v, changed %v", got[0].Data["version"], on.Data["version"], changed.Data["version"])
	}
	pool := b.pool(dsn)
	for _, m := range got {
		if m.Subject != unit || m.Key != unit || m.Headers["content-type"] != cloudevents.MediaType {
			t.Fatalf("%s: subject %q key %q headers %v", m.name(), m.Subject, m.Key, m.Headers)
		}
		if n := countRows(t, pool, `SELECT count(*) FROM outbox_events WHERE event_id = $1 AND published_at IS NOT NULL`, m.ID); n != 1 {
			t.Fatalf("%s: the id %s is in %d published outbox rows, want 1", m.name(), m.ID, n)
		}
	}
	if n := countRows(t, pool, `SELECT count(*) FROM outbox_events WHERE key = convert_to($1, 'UTF8')`, unit); n != 3 {
		t.Fatalf("outbox rows of the unit = %d, want 3", n)
	}
}

// Every way a person's use of a unit ends publishes EquipmentSignedOff with its reason, and then the unit's change,
// at the same version: a sign-off, a supervisor, the cap, a defect report and taking the unit out of service.
func TestEveryUndoOfInUsePublishesSignedOff(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	b := boot(t, dsn, map[string]string{"SESSION_SWEEP_INTERVAL": "10s"})
	pool := b.pool(dsn)
	type way struct {
		unit, reason, status, change string
		undo                         func(session string)
	}
	ways := []way{
		{"PJ-01", "OPERATOR", "AVAILABLE", "", func(id string) { b.call("POST", "/equipment-sessions/"+id+"/sign-offs", "off-1", "") }},
		{"PJ-02", "SUPERVISOR", "AVAILABLE", "", func(id string) {
			b.call("POST", "/equipment-sessions/"+id+"/sign-offs", "off-2", `{"reason_code":"SUPERVISOR"}`)
		}},
		{"PJ-03", "SESSION_EXPIRED", "AVAILABLE", "", func(id string) {
			if _, err := pool.Exec(context.Background(), `UPDATE equipment_sessions SET started_at = now() - interval '13 hours' WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
			waitFor(t, 40*time.Second, "the sweep to end the session", func() bool {
				_, _, got := b.call("GET", "/equipment-sessions/"+id, "", "")
				return asMap(t, got)["status"] == "ENDED"
			})
		}},
		{"PJ-04", "UNIT_OUT_OF_SERVICE", "OUT_OF_SERVICE", "DEFECT_REPORTED", func(string) { b.call("POST", "/sites/WH1/equipment-units/PJ-04/defect-reports", "defect-4", "") }},
		{"PJ-05", "UNIT_OUT_OF_SERVICE", "OUT_OF_SERVICE", "REPAIR", func(string) {
			b.call("POST", "/sites/WH1/equipment-units/PJ-05/out-of-service-periods", "oos-5", `{"reason":"REPAIR"}`)
		}},
	}
	sessions := map[string]string{}
	for i, w := range ways {
		b.defineAndRegister(w.unit)
		sessions[w.unit] = b.signOn(w.unit, fmt.Sprintf("A-%d", i+1))
	}
	for _, w := range ways {
		w.undo(sessions[w.unit])
	}
	for _, w := range ways {
		unit := b.unitIDOf(w.unit)
		got := waitForMessages(t, unit, 5)
		off, change := got[3], got[4]
		if off.name() != "EquipmentSignedOff" || off.Data["reason_code"] != w.reason || off.Data["unit_status"] != w.status ||
			change.name() != "EquipmentAvailabilityChanged" || change.Data["status"] != w.status || change.Data["reason_code"] != nilIfEmpty(w.change) {
			t.Fatalf("%s: the undo published %s %v then %s %v, want a SignedOff for %s (unit %s) and the change", w.unit, off.name(), off.Data, change.name(), change.Data, w.reason, w.status)
		}
		if off.Data["version"] != change.Data["version"] || off.Data["session_id"] != sessions[w.unit] {
			t.Fatalf("%s: versions %v and %v, session %v want %s", w.unit, off.Data["version"], change.Data["version"], off.Data["session_id"], sessions[w.unit])
		}
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// The API serves while Kafka is away: /readyz looks at Postgres only, commands succeed, and the events wait in the
// outbox, counted by the pending gauge.
func TestTheAPIServesAndReadinessHoldsWhileKafkaIsAway(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	b := boot(t, dsn, map[string]string{"KAFKA_BROKERS": "127.0.0.1:1", "OUTBOX_RELAY_INTERVAL": "20ms"})
	b.defineAndRegister("PJ-01")
	if code, _, body := b.call("GET", "/readyz", "", ""); code != 200 {
		t.Fatalf("/readyz = %d %s with Kafka away", code, body)
	}
	waitFor(t, 30*time.Second, "the pending gauge to count the two events", func() bool {
		_, _, body := b.call("GET", "/metrics", "", "")
		return strings.Contains(string(body), "equipment_management_outbox_pending 2\n") && strings.Contains(string(body), "equipment_management_outbox_failed_total ")
	})
}
