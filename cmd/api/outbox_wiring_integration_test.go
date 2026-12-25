//go:build integration

package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

const putPublished = `INSERT INTO outbox_events (event_id, topic, event_type, key, value, created_at, published_at, attempts)
	VALUES ($1, 't', 'x', '\x6b', '\x6b', now() - $2::interval, now() - $2::interval, 1)`

const (
	relayPasses = "equipment_management_outbox_relay_passes_total"
	purgePasses = "equipment_management_outbox_purge_passes_total"
)

// metric reads one unlabelled sample of /metrics.
func (b *booted) metric(name string) float64 {
	b.t.Helper()
	_, _, body := b.call("GET", "/metrics", "", "")
	for _, line := range strings.Split(string(body), "\n") {
		if v, ok := strings.CutPrefix(line, name+" "); ok {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				b.t.Fatalf("metric %s = %q: %v", name, v, err)
			}
			return f
		}
	}
	b.t.Fatalf("metric %s is not exposed", name)
	return 0
}

// waitForPasses waits until a background loop has finished at least n passes, read from its counter on /metrics. A test
// that writes a row and relies on "the first pass at boot found nothing" must not sleep for that: on a slow runner the
// first pass runs after the write and takes the row.
func (b *booted) waitForPasses(counter string, n int) {
	b.t.Helper()
	waitFor(b.t, 60*time.Second, fmt.Sprintf("%s to reach %d", counter, n), func() bool { return b.metric(counter) >= float64(n) })
}

// OUTBOX_RETENTION reaches the purge: with a one hour retention a row published two hours ago is purged and one
// published 30 minutes ago stays (the default of seven days would keep both).
func TestTheOutboxRetentionVariableReachesThePurge(t *testing.T) {
	dsn := pgtest.URL(t)
	pool := pgtest.Open(t, dsn)
	for id, age := range map[string]string{"old": "2 hours", "recent": "30 minutes"} {
		if _, err := pool.Exec(context.Background(), putPublished, id, age); err != nil {
			t.Fatal(err)
		}
	}
	_ = boot(t, dsn, map[string]string{"OUTBOX_RETENTION": "1h", "IDEMPOTENCY_PURGE_INTERVAL": "50ms"})
	waitFor(t, 15*time.Second, "the two hour old published row to be purged", func() bool {
		return countRows(t, pool, `SELECT count(*) FROM outbox_events WHERE event_id = 'old'`) == 0
	})
	if n := countRows(t, pool, `SELECT count(*) FROM outbox_events WHERE event_id = 'recent'`); n != 1 {
		t.Fatalf("the row published 30 minutes ago is inside the one hour retention, rows = %d", n)
	}
}

// IDEMPOTENCY_PURGE_INTERVAL paces the outbox purge too, on the same loop: a row that becomes purgeable after the boot is
// purged within a few intervals, not after the default hour, and the purge counts what it deleted.
func TestTheOutboxPurgeRunsOnThePurgeInterval(t *testing.T) {
	dsn := pgtest.URL(t)
	pool := pgtest.Open(t, dsn)
	b := boot(t, dsn, map[string]string{"OUTBOX_RETENTION": "1h", "IDEMPOTENCY_PURGE_INTERVAL": "50ms"})
	b.waitForPasses(purgePasses, 1) // the first pass at boot found nothing: the row is written after it
	if _, err := pool.Exec(context.Background(), putPublished, "late", "2 hours"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 15*time.Second, "the row to be purged by a later pass", func() bool {
		return countRows(t, pool, `SELECT count(*) FROM outbox_events WHERE event_id = 'late'`) == 0
	})
	waitFor(t, 15*time.Second, "the purged rows counter", func() bool { return b.metric("equipment_management_outbox_purged_rows_total") >= 1 })
}

// OUTBOX_MAX_ATTEMPTS reaches the relay and a parked row is counted: with the broker unreachable and a cap of two, the
// row stops being retried at two attempts, and the parked gauge counts it against that cap (a cap left at the default
// would count none).
func TestAParkedRowIsCountedAndTheCapVariableReachesTheRelay(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	b := boot(t, dsn, map[string]string{"KAFKA_BROKERS": "127.0.0.1:1", "OUTBOX_MAX_ATTEMPTS": "2", "OUTBOX_RELAY_INTERVAL": "20ms"})
	pool := b.pool(dsn)
	b.call("POST", "/equipment-types", "def-jack", jackBody)
	waitFor(t, 60*time.Second, "the parked gauge to show the row", func() bool {
		_, _, body := b.call("GET", "/metrics", "", "")
		return strings.Contains(string(body), "equipment_management_outbox_parked 1\n") && strings.Contains(string(body), "equipment_management_outbox_pending 1\n")
	})
	// The relay keeps passing (every 20ms) and the parked row is no longer claimed: three more passes, no third attempt.
	b.waitForPasses(relayPasses, int(b.metric(relayPasses))+3)
	if n := countRows(t, pool, `SELECT max(attempts) FROM outbox_events`); n != 2 {
		t.Fatalf("attempts after three more passes = %d, want the cap of 2", n)
	}
}

// OUTBOX_RELAY_INTERVAL reaches the relay: with a one minute interval the first pass (at boot, empty) is followed by a
// wait, so a row written afterwards is still unpublished three seconds later (the default of 500ms would have published it).
func TestTheRelayIntervalVariableReachesTheRelay(t *testing.T) {
	dsn := pgtest.EmptyURL(t)
	b := boot(t, dsn, map[string]string{"OUTBOX_RELAY_INTERVAL": "1m"})
	pool := b.pool(dsn)
	b.waitForPasses(relayPasses, 1) // the first pass at boot found nothing: the row is written after it
	b.call("POST", "/equipment-types", "def-jack", jackBody)
	time.Sleep(3 * time.Second) // what is observed is an absence: no second pass within the configured minute
	if n := b.metric(relayPasses); n != 1 {
		t.Fatalf("relay passes after three seconds = %v, want only the one at boot: the relay waits the configured minute", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM outbox_events WHERE published_at IS NULL`); n != 1 {
		t.Fatalf("unpublished rows after three seconds = %d, want 1: the relay waits the configured minute", n)
	}
}
