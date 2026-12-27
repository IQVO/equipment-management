package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The composition root's boot contract (ADR 0014): a boot error is one JSON line naming every bad variable, the
// listener binds before anything is read, the migrations run on their own DSN, the shutdown drains before the pool closes.

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// deadDB is a Postgres DSN nothing listens on: the boot migrations fail at once.
const deadDB = "postgres://equipment@127.0.0.1:1/equipment?sslmode=disable&connect_timeout=1"

func bootEnv(addr string) func(string) string {
	return env(map[string]string{"MCP_ADDR": addr, "DATABASE_URL": deadDB})
}

// A boot error is ONE JSON line naming every bad variable, and the exit code is 1.
func TestABootErrorIsOneJSONLineNamingEveryBadVariable(t *testing.T) {
	var buf bytes.Buffer
	if code := boot(&buf, env(map[string]string{"LOG_LEVEL": "verbose"})); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	var rec map[string]any
	if len(lines) != 1 || json.Unmarshal([]byte(lines[0]), &rec) != nil {
		t.Fatalf("boot output = %q, want one JSON line", buf.String())
	}
	msg, _ := rec["error"].(string)
	for _, v := range []string{"DATABASE_URL", "LOG_LEVEL"} {
		if rec["level"] != "ERROR" || !strings.Contains(msg, v) {
			t.Errorf("boot error record %v does not name %s", rec, v)
		}
	}
}

// LOG_LEVEL: unset is info; set, it is trimmed and case-insensitive; set-but-unknown is a boot error.
func TestLogLevelIsValidatedAtBoot(t *testing.T) {
	for level, ok := range map[string]bool{"": true, "debug": true, " DEBUG ": true, "Warn": true, "warning": true, "error": true,
		"verbose": false, " ": false, "0": false} {
		_, err := loadBootConfig(env(map[string]string{"LOG_LEVEL": level, "DATABASE_URL": "postgres://db"}))
		if ok != (err == nil) || (!ok && !strings.Contains(err.Error(), "LOG_LEVEL")) {
			t.Errorf("LOG_LEVEL=%q: err = %v, want accepted=%v", level, err, ok)
		}
	}
	if l := newLogger(io.Discard, " DEBUG "); !l.Enabled(context.Background(), slog.LevelDebug) {
		t.Error("an accepted upper-case level is not honoured")
	}
}

func TestBootConfigDefaultsAndOverrides(t *testing.T) {
	c, err := loadBootConfig(env(map[string]string{"DATABASE_URL": "postgres://db"}))
	if err != nil || c.addr != ":8090" || c.migrationsURL != "postgres://db" || c.serviceName != "equipment-management-mcp" ||
		c.otlpEndpoint != "" || c.serviceVersion != "" || c.logLevel != "info" {
		t.Fatalf("defaults = %+v (%v)", c, err)
	}
	c, err = loadBootConfig(env(map[string]string{"DATABASE_URL": "postgres://db", "MCP_ADDR": ":9", "MIGRATIONS_DATABASE_URL": "postgres://direct",
		"OTEL_SERVICE_NAME": "x", "SERVICE_VERSION": "v1", "OTEL_EXPORTER_OTLP_ENDPOINT": "c:4317", "LOG_LEVEL": "debug"}))
	if err != nil || c.addr != ":9" || c.migrationsURL != "postgres://direct" || c.serviceName != "x" || c.serviceVersion != "v1" ||
		c.otlpEndpoint != "c:4317" || c.logLevel != "debug" {
		t.Fatalf("overrides = %+v (%v)", c, err)
	}
}

// Postgres is the only runtime: a missing DATABASE_URL is a boot error naming it, and no Kafka variable is read.
func TestBootConfigNeedsOnlyTheDatabase(t *testing.T) {
	if _, err := loadBootConfig(func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "DATABASE_URL is required") {
		t.Fatalf("err = %v, want DATABASE_URL is required", err)
	}
	if _, err := loadBootConfig(env(map[string]string{"DATABASE_URL": "x"})); err != nil {
		t.Fatalf("a database URL alone is a configuration: %v", err)
	}
}

// The listener is bound BEFORE buildReads, so a busy address is the boot error (at once) rather than surfacing only
// after the migrations and the pool were set up.
func TestABusyAddressIsTheBootErrorBeforeAnyRead(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()
	err = run(context.Background(), io.Discard, bootEnv(busy.Addr().String()))
	if !errors.Is(err, syscall.EADDRINUSE) || strings.Contains(err.Error(), "migrations") {
		t.Fatalf("boot on a busy address = %v, want the bind error before any read is wired", err)
	}
}

// When buildReads fails after the bind, the listener is closed (the port is free again).
func TestAFailedBuildReadsClosesTheListener(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := probe.Addr().String()
	_ = probe.Close()
	if err := run(context.Background(), io.Discard, bootEnv(addr)); err == nil || !strings.Contains(err.Error(), "migrations") {
		t.Fatalf("boot against a dead database = %v, want the migrations error", err)
	}
	again, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("the listener on %s was left open after the failed boot: %v", addr, err)
	}
	_ = again.Close()
}

// The boot migrations run on MIGRATIONS_DATABASE_URL, never on DATABASE_URL (the pooler): a bogus migrations URL is the
// error, and it names itself.
func TestBuildReadsMigratesOnTheMigrationsDSN(t *testing.T) {
	_, err := buildReads(context.Background(), bootConfig{databaseURL: deadDB, migrationsURL: "bogus://direct"})
	if err == nil || !strings.Contains(err.Error(), "migrations") || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("buildReads = %v, want the migrations error of MIGRATIONS_DATABASE_URL (bogus://direct)", err)
	}
}

// Shutdown order: when the run context ends, serve drains the in-flight request BEFORE it returns, so run's deferred
// pool close (and then the telemetry flush) can never cut a read in half.
func TestServeDrainsTheInFlightRequestBeforeReturning(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	}), ReadHeaderTimeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, srv, ln) }()
	answered := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			answered <- "error: " + err.Error()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		answered <- string(b)
	}()
	<-started
	cancel()
	select {
	case err := <-served:
		t.Fatalf("serve returned (%v) while a request was in flight", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if got := <-answered; got != "done" {
		t.Fatalf("the in-flight request = %q, want it drained to completion", got)
	}
	if err := <-served; err != nil {
		t.Fatalf("serve after the drain = %v", err)
	}
}

func TestServeReturnsAListenerFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	if err := serve(context.Background(), &http.Server{ReadHeaderTimeout: time.Second}, ln); err == nil {
		t.Fatal("serve on a closed listener returned nil")
	}
}

func TestStartTelemetryReturnsAFlush(t *testing.T) {
	flush, err := startTelemetry(newLogger(io.Discard, "info"), "equipment-management-mcp", "", "")
	if err != nil {
		t.Fatal(err)
	}
	flush()
}

func TestHealthzAndBothMCPMounts(t *testing.T) {
	hit := 0
	h := newRouter(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hit++; w.WriteHeader(http.StatusAccepted) }), slog.Default(), "equipment-management-mcp")
	// /healthz is probed with GET only: the Mount("/") serves every method /healthz does not register.
	for path, want := range map[string]int{"/healthz": 200, "/mcp": 202, "/": 202} {
		method := "POST"
		if path == "/healthz" {
			method = "GET"
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		if rec.Code != want {
			t.Fatalf("%s = %d, want %d", path, rec.Code, want)
		}
	}
	if hit != 2 {
		t.Fatalf("the MCP handler served %d requests, want 2", hit)
	}
}

// Probes fire every few seconds per pod: they leave no request log line, while a real request leaves one carrying its
// route and a request id, and never its body, header or query.
func TestProbesAreNotLoggedAndRequestsAre(t *testing.T) {
	var buf bytes.Buffer
	h := newRouter(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }), newLogger(&buf, "info"), "equipment-management-mcp")
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	if buf.Len() != 0 {
		t.Fatalf("a probe was logged: %s", buf.String())
	}
	req := httptest.NewRequest("POST", "/mcp?secret=q", strings.NewReader("body-secret"))
	req.Header.Set("Authorization", "Bearer header-secret")
	h.ServeHTTP(httptest.NewRecorder(), req)
	line := buf.String()
	for _, want := range []string{`"msg":"request"`, `"status":202`, `"request_id"`} {
		if !strings.Contains(line, want) {
			t.Errorf("the request log %s lacks %s", line, want)
		}
	}
	for _, leak := range []string{"secret"} {
		if strings.Contains(line, leak) {
			t.Errorf("the request log leaks %q: %s", leak, line)
		}
	}
}
