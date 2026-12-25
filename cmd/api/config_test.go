package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{"DATABASE_URL": "postgres://db", "KAFKA_BROKERS": "k:9092"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.httpAddr != ":8080" || cfg.migrationsURL != "postgres://db" || cfg.drainDelay != 5*time.Second || cfg.purgeInterval != time.Hour || cfg.sweepInterval != time.Minute || cfg.serviceName != "equipment-management" {
		t.Fatalf("defaults = %+v", cfg)
	}
}

func TestLoadConfigReadsEveryVariable(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{
		"DATABASE_URL": "postgres://db", "KAFKA_BROKERS": "k:9092",
		"MIGRATIONS_DATABASE_URL": "postgres://direct", "HTTP_ADDR": ":9090", "SHUTDOWN_DRAIN_DELAY": "0s",
		"IDEMPOTENCY_PURGE_INTERVAL": "90s", "SESSION_SWEEP_INTERVAL": "30s", "LOG_LEVEL": "debug", "OTEL_SERVICE_NAME": "em", "OTEL_EXPORTER_OTLP_ENDPOINT": "collector:4317", "SERVICE_VERSION": "1.2.3",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.httpAddr != ":9090" || cfg.migrationsURL != "postgres://direct" || cfg.drainDelay != 0 || cfg.purgeInterval != 90*time.Second || cfg.sweepInterval != 30*time.Second || cfg.logLevel != "debug" ||
		cfg.serviceName != "em" || cfg.otlpEndpoint != "collector:4317" || cfg.serviceVersion != "1.2.3" {
		t.Fatalf("config = %+v", cfg)
	}
}

// The broker list and the four outbox variables are read, the list split on commas and trimmed.
func TestLoadConfigReadsTheKafkaAndOutboxVariables(t *testing.T) {
	cfg, err := loadConfig(env(map[string]string{
		"DATABASE_URL": "postgres://db", "KAFKA_BROKERS": "k1:9092, k2:9092", "OUTBOX_RELAY_INTERVAL": "250ms",
		"OUTBOX_BATCH_SIZE": "7", "OUTBOX_MAX_ATTEMPTS": "3", "OUTBOX_RETENTION": "48h",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.kafkaBrokers, "|") != "k1:9092|k2:9092" || cfg.relayInterval != 250*time.Millisecond || cfg.relayBatch != 7 || cfg.maxAttempts != 3 || cfg.retention != 48*time.Hour {
		t.Fatalf("config = %+v", cfg)
	}
}

// A boot error names every variable that is wrong at once, before the listener binds.
func TestLoadConfigNamesEveryProblemAtOnce(t *testing.T) {
	_, err := loadConfig(env(map[string]string{"SHUTDOWN_DRAIN_DELAY": "soon", "IDEMPOTENCY_PURGE_INTERVAL": "never", "SESSION_SWEEP_INTERVAL": "often", "OUTBOX_BATCH_SIZE": "many"}))
	for _, name := range []string{"DATABASE_URL", "KAFKA_BROKERS", "SHUTDOWN_DRAIN_DELAY", "IDEMPOTENCY_PURGE_INTERVAL", "SESSION_SWEEP_INTERVAL", "OUTBOX_BATCH_SIZE"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("error = %v, want %s named", err, name)
		}
	}
}

func TestDrainDelayBounds(t *testing.T) {
	for raw, ok := range map[string]bool{"": true, "0s": true, "5s": true, "5m": true, "5m1s": false, "-1s": false, "5": false, "x": false} {
		if _, err := parseDrainDelay(raw); (err == nil) != ok {
			t.Errorf("parseDrainDelay(%q) = %v, ok %v", raw, err, ok)
		}
	}
}

func TestPurgeIntervalBounds(t *testing.T) {
	for raw, ok := range map[string]bool{"": true, "1ms": true, "1h": true, "24h": true, "24h1s": false, "0s": false, "0": false, "-1h": false, "1": false, "x": false} {
		if d, err := parsePurgeInterval(raw); (err == nil) != ok {
			t.Errorf("parsePurgeInterval(%q) = %v, %v; ok want %v", raw, d, err, ok)
		}
	}
	if d, _ := parsePurgeInterval(""); d != time.Hour {
		t.Errorf("default purge interval = %v, want 1h", d)
	}
}

// The sweep interval is from 10 seconds to an hour, one minute by default: below it the sweep would load the database for
// nothing, above it a forgotten session would hold its unit for a long time past the cap.
func TestSweepIntervalBounds(t *testing.T) {
	for raw, ok := range map[string]bool{"": true, "10s": true, "1m": true, "1h": true, "9s": false, "9.999s": false, "1h1s": false, "0s": false, "-1m": false, "60": false, "x": false} {
		if d, err := parseSweepInterval(raw); (err == nil) != ok {
			t.Errorf("parseSweepInterval(%q) = %v, %v; ok want %v", raw, d, err, ok)
		}
	}
	if d, _ := parseSweepInterval(""); d != time.Minute {
		t.Errorf("default sweep interval = %v, want 1m", d)
	}
}

func TestNewLoggerLevels(t *testing.T) {
	ctx := context.Background()
	if !newLogger("debug").Enabled(ctx, -4) || newLogger("error").Enabled(ctx, 0) || !newLogger("").Enabled(ctx, 0) || newLogger("warning").Enabled(ctx, 0) {
		t.Fatal("log levels are wrong")
	}
}

// Any duration the standard library prints is read back when it is inside the bounds and refused when it is outside.
func TestPropIntervalsAreAcceptedExactlyInsideTheirBounds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := time.Duration(rapid.Int64Range(-int64(48*time.Hour), int64(48*time.Hour)).Draw(t, "d"))
		got, err := parsePurgeInterval(d.String())
		if inside := d > 0 && d <= maxPurgeInterval; (err == nil) != inside || (inside && got != d) {
			t.Fatalf("parsePurgeInterval(%q) = %v, %v", d, got, err)
		}
		got, err = parseSweepInterval(d.String())
		if inside := d >= minSweepInterval && d <= maxSweepInterval; (err == nil) != inside || (inside && got != d) {
			t.Fatalf("parseSweepInterval(%q) = %v, %v", d, got, err)
		}
		got, err = parseDrainDelay(d.String())
		if inside := d >= 0 && d <= maxDrainDelay; (err == nil) != inside || (inside && got != d) {
			t.Fatalf("parseDrainDelay(%q) = %v, %v", d, got, err)
		}
	})
}
