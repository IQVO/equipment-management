//go:build integration

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

// The sweep loop runs in the booted process: it ends a session that outlived the cap of its site (the default, 12
// hours), makes the unit available again, counts it on /metrics, and the process stops cleanly with the loop in it.
func TestTheSweepLoopRunsInTheBootedProcessAndEndsASessionPastItsCap(t *testing.T) {
	dsn := pgtest.URL(t)
	pool := pgtest.Open(t, dsn)
	b := boot(t, dsn, map[string]string{"SESSION_SWEEP_INTERVAL": "10s"})
	if code, _, body := b.call("POST", "/equipment-types", "def-cart", `{"code":"tote-cart","name":"Tote cart","class":"DEVICE"}`); code != 201 {
		t.Fatalf("define = %d %s", code, body)
	}
	if code, _, body := b.call("POST", "/sites/WH1/equipment-units", "reg-cart", `{"unit_code":"TC-01","type_code":"tote-cart"}`); code != 201 {
		t.Fatalf("register = %d %s", code, body)
	}
	code, _, body := b.call("POST", "/sites/WH1/equipment-units/TC-01/sessions", "signon-1", `{"associate_id":"A-1"}`)
	if code != 201 {
		t.Fatalf("sign-on = %d %s", code, body)
	}
	id, _ := asMap(t, body)["session_id"].(string)
	// The first pass ran at boot, before the session was old: this one is made old now and the next pass finds it.
	if _, err := pool.Exec(context.Background(), `UPDATE equipment_sessions SET started_at = now() - interval '13 hours' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 40*time.Second, "the sweep to end the session", func() bool {
		_, _, got := b.call("GET", "/equipment-sessions/"+id, "", "")
		m := asMap(t, got)
		return m["status"] == "ENDED" && m["ended_reason"] == "SESSION_EXPIRED"
	})
	if _, _, unit := b.call("GET", "/sites/WH1/equipment-units/TC-01", "", ""); asMap(t, unit)["status"] != "AVAILABLE" {
		t.Fatalf("the unit after the sweep = %s", unit)
	}
	waitFor(t, 15*time.Second, "the counters to show the pass", func() bool {
		_, _, metrics := b.call("GET", "/metrics", "", "")
		text := string(metrics)
		return strings.Contains(text, "equipment_management_session_sweep_ended_total 1\n") && strings.Contains(text, "equipment_management_sessions_active 0\n")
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
}
