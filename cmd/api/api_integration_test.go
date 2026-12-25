//go:build integration

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/testing/kafkatest"
	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// booted is one running api process-in-a-goroutine over a fresh database.
type booted struct {
	t      *testing.T
	base   string
	cancel context.CancelFunc
	done   chan error
}

func boot(t *testing.T, dsn string, extra map[string]string) *booted {
	t.Helper()
	// The broker is a real one in a container of its own, with the topic made explicitly: the service never creates it.
	kafkatest.EnsureTopic(t, "warehouse.equipment-management.events")
	env := map[string]string{
		"DATABASE_URL": dsn, "KAFKA_BROKERS": strings.Join(kafkatest.Brokers(t), ","), "HTTP_ADDR": "127.0.0.1:0", "SHUTDOWN_DRAIN_DELAY": "0s", "LOG_LEVEL": "error",
	}
	for k, v := range extra {
		env[k] = v
	}
	ctx, cancel := context.WithCancel(context.Background())
	b := &booted{t: t, cancel: cancel, done: make(chan error, 1)}
	addr := make(chan string, 1)
	go func() { b.done <- runWith(ctx, func(k string) string { return env[k] }, func(a string) { addr <- a }) }()
	select {
	case a := <-addr:
		b.base = "http://" + a
	case err := <-b.done:
		t.Fatalf("the api stopped before it listened: %v", err)
	case <-time.After(60 * time.Second):
		t.Fatal("the api did not listen within 60s")
	}
	t.Cleanup(func() { cancel(); <-time.After(50 * time.Millisecond) })
	return b
}

func (b *booted) call(method, path, key, body string) (int, http.Header, []byte) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.base+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, raw
}

func asMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("not JSON: %s", raw)
	}
	return m
}

const jackBody = `{"code":"pallet-jack","name":"Pallet jack","class":"MOBILE_AID","capabilities":["hu:pallet"],"limits":{"max_load_kg":2000,"positions":2}}`

// The whole flow through HTTP, the use cases and a real Postgres: define a type, register units, page the listing, run
// the availability commands and replay a creation under one key.
func TestFlowThroughHTTPOverPostgres(t *testing.T) {
	b := boot(t, pgtest.EmptyURL(t), nil) // the boot runs the migrations itself
	if code, _, body := b.call("POST", "/equipment-types", "def-1", jackBody); code != 201 {
		t.Fatalf("define = %d %s", code, body)
	}
	for _, c := range []string{"PJ-01", "PJ-02", "PJ-03"} {
		if code, _, body := b.call("POST", "/sites/WH1/equipment-units", "reg-"+c, `{"unit_code":"`+c+`","type_code":"pallet-jack"}`); code != 201 {
			t.Fatalf("register %s = %d %s", c, code, body)
		}
	}
	if seen, pages := b.walkListing("/sites/WH1/equipment-units?limit=2"); seen != 3 || pages != 2 {
		t.Fatalf("listing walked %d units in %d pages, want 3 in 2", seen, pages)
	}
	b.availabilityCommands()
	code, _, first := b.call("POST", "/sites/WH1/equipment-units", "reg-PJ-01", `{"unit_code":"PJ-01","type_code":"pallet-jack"}`)
	code2, hdr, again := b.call("POST", "/sites/WH1/equipment-units", "reg-PJ-01", `{"unit_code":"PJ-01","type_code":"pallet-jack"}`)
	if code != 201 || code2 != 201 || string(first) != string(again) || hdr.Get("Idempotency-Replayed") != "true" {
		t.Fatalf("replay = %d %d replayed=%q identical=%v", code, code2, hdr.Get("Idempotency-Replayed"), string(first) == string(again))
	}
}

// availabilityCommands takes PJ-01 through charging and out of service and back.
func (b *booted) availabilityCommands() {
	b.t.Helper()
	const unit = "/sites/WH1/equipment-units/PJ-01"
	for i, step := range []struct{ path, status string }{
		{"/charging-starts", "CHARGING"}, {"/charging-ends", "AVAILABLE"}, {"/out-of-service-periods", "OUT_OF_SERVICE"}, {"/returns-to-service", "AVAILABLE"},
	} {
		body := ""
		if step.status == "OUT_OF_SERVICE" {
			body = `{"reason":"REPAIR"}`
		}
		code, _, raw := b.call("POST", unit+step.path, "cmd-"+strconv.Itoa(i), body)
		if m := asMap(b.t, raw); code != 200 || m["status"] != step.status {
			b.t.Fatalf("%s = %d %s, want status %s", step.path, code, raw, step.status)
		}
	}
	if code, _, raw := b.call("POST", unit+"/charging-ends", "cmd-bad", ""); code != 409 || asMap(b.t, raw)["type"] == nil {
		b.t.Fatalf("charging-ends of an available unit = %d %s, want 409", code, raw)
	}
}

// walkListing follows nextCursor to the end and returns the units and pages it read.
func (b *booted) walkListing(path string) (seen, pages int) {
	b.t.Helper()
	cursor := ""
	for {
		p := path
		if cursor != "" {
			p += "&cursor=" + cursor
		}
		code, _, body := b.call("GET", p, "", "")
		page := asMap(b.t, body)
		if code != 200 {
			b.t.Fatalf("list = %d %s", code, body)
		}
		seen += len(page["items"].([]any))
		pages++
		next, _ := page["nextCursor"].(string)
		if next == "" {
			return seen, pages
		}
		cursor = next
	}
}

// Readiness, liveness and metrics are served by the booted process, and the metrics name the requests it handled.
func TestProbesAndMetricsOverPostgres(t *testing.T) {
	b := boot(t, pgtest.URL(t), nil)
	for _, path := range []string{"/healthz", "/readyz"} {
		if code, _, body := b.call("GET", path, "", ""); code != 200 {
			t.Fatalf("%s = %d %s", path, code, body)
		}
	}
	b.call("GET", "/equipment-types", "", "")
	_, _, body := b.call("GET", "/metrics", "", "")
	if !strings.Contains(string(body), `equipment_management_http_requests_total{method="GET",route="/equipment-types",status="200"} 1`) {
		t.Fatalf("metrics do not count the request:\n%.600s", body)
	}
}

// A request that is mid-flight when the shutdown starts is finished, not cut: Shutdown waits for the active connection.
func TestAnInFlightRequestIsFinishedByTheGracefulShutdown(t *testing.T) {
	b := boot(t, pgtest.URL(t), map[string]string{"SHUTDOWN_DRAIN_DELAY": "0s"})
	conn, err := net.Dial("tcp", strings.TrimPrefix(b.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	head := "POST /equipment-types HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nIdempotency-Key: inflight-1\r\nContent-Length: " + strconv.Itoa(len(jackBody)) + "\r\n\r\n"
	half := len(jackBody) / 2
	if _, err := conn.Write([]byte(head + jackBody[:half])); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the server has read the headers: the connection is active
	b.cancel()
	time.Sleep(300 * time.Millisecond) // the shutdown has started
	if _, err := conn.Write([]byte(jackBody[half:])); err != nil {
		t.Fatalf("the connection was cut by the shutdown: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no answer for the in-flight request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("the in-flight request answered %d, want 201", resp.StatusCode)
	}
	select {
	case err := <-b.done:
		if err != nil {
			t.Fatalf("shutdown error: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the api did not stop after the in-flight request")
	}
}

const insertKey = `INSERT INTO idempotency_keys (key, fingerprint, status, content_type, body, created_at) VALUES ($1, 'fp', 201, '', ''::bytea, now() - $2::interval)`

// The purge loop runs in the booted process: it deletes the answers past the window and its grace, keeps the rest,
// counts what it deleted on /metrics, and stops with the process.
func TestThePurgeLoopRunsInTheBootedProcessAndStopsWithIt(t *testing.T) {
	dsn := pgtest.URL(t)
	pool := pgtest.Open(t, dsn)
	ctx := context.Background()
	b := boot(t, dsn, map[string]string{"IDEMPOTENCY_PURGE_INTERVAL": "50ms"})
	for key, age := range map[string]string{"old": "26 hours", "within-grace": "24 hours 1 minute", "recent": "23 hours", "new": "0 seconds"} {
		if _, err := pool.Exec(ctx, insertKey, key, age); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, 15*time.Second, "the 26 hour row to be purged", func() bool { return rowsOf(t, pool, "old") == 0 })
	for _, key := range []string{"within-grace", "recent", "new"} {
		if rowsOf(t, pool, key) != 1 {
			t.Errorf("the purge removed %q, which is inside the window or its grace", key)
		}
	}
	waitFor(t, 5*time.Second, "the purged-rows counter to show the row", func() bool {
		_, _, body := b.call("GET", "/metrics", "", "")
		return strings.Contains(string(body), "equipment_management_idempotency_purged_rows_total 1\n")
	})
	b.cancel()
	select {
	case err := <-b.done:
		if err != nil {
			t.Fatalf("stop error: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the api did not stop")
	}
	if _, err := pool.Exec(ctx, insertKey, "late", "48 hours"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if rowsOf(t, pool, "late") != 1 {
		t.Fatal("the purge loop kept running after the process stopped")
	}
}

func rowsOf(t *testing.T, pool *pgxpool.Pool, key string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM idempotency_keys WHERE key = $1`, key).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitFor(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// A missing DATABASE_URL is a boot error before the listener binds.
func TestBootRefusesWithoutADatabaseURL(t *testing.T) {
	err := runWith(context.Background(), func(string) string { return "" }, func(string) { t.Fatal("listened without a database") })
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("error = %v, want DATABASE_URL named", err)
	}
}
