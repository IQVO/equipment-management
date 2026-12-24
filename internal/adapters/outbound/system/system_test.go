package system_test

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/application/ports"
)

var (
	_ ports.Clock       = system.Clock{}
	_ ports.IDGenerator = (*system.IDGenerator)(nil)
)

// The Postgres adapter stores instants at microsecond precision, so the clock hands out none finer: an instant a
// command stamps on an aggregate must equal the one read back.
func TestClockReadsTheWallClockInUTCAtMicrosecondPrecision(t *testing.T) {
	before := time.Now().Truncate(time.Microsecond)
	got := system.Clock{}.Now()
	after := time.Now()
	if got.Before(before) || got.After(after) {
		t.Fatalf("Now() = %v, outside [%v, %v]", got, before, after)
	}
	if got.Location() != time.UTC {
		t.Fatalf("Now() is in %v, want UTC", got.Location())
	}
	clock := system.Clock{}
	for range 200 {
		if n := clock.Now().Nanosecond(); n%1000 != 0 {
			t.Fatalf("Now() has %d nanoseconds, want a whole number of microseconds", n)
		}
	}
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

// A fixed clock and fixed random bytes give the one id the layout of RFC 9562 prescribes.
func TestIDLayoutFollowsRFC9562(t *testing.T) {
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ones := bytes.NewReader(bytes.Repeat([]byte{0xff}, 30))
	g := system.NewIDGeneratorFrom(fixedClock{at}, ones)
	want := formatMillis(at.UnixMilli()) + "-7fff-bfff-ffffffffffff"
	if got := g.NewUnitID().String(); got != want {
		t.Fatalf("unit id = %s, want %s", got, want)
	}
	if got := g.NewInspectionID().String(); got != want {
		t.Fatalf("inspection id = %s, want %s", got, want)
	}
	if got := g.NewSessionID().String(); got != want {
		t.Fatalf("session id = %s, want %s", got, want)
	}
	zeros := system.NewIDGeneratorFrom(fixedClock{time.UnixMilli(0)}, bytes.NewReader(make([]byte, 10)))
	if got, want := zeros.NewUnitID().String(), "00000000-0000-7000-8000-000000000000"; got != want {
		t.Fatalf("id = %s, want %s", got, want)
	}
}

// formatMillis writes 48 bits as the first two groups of a UUID.
func formatMillis(ms int64) string {
	const hex = "0123456789abcdef"
	var sb strings.Builder
	for i := 11; i >= 0; i-- {
		sb.WriteByte(hex[(ms>>(4*i))&0xf])
		if i == 4 {
			sb.WriteByte('-')
		}
	}
	return sb.String()
}

// Real ids of all three kinds are canonical version 7 UUIDs and do not repeat.
func TestRealIDsAreValidAndUnique(t *testing.T) {
	g := system.NewIDGenerator()
	v7 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		units, inspections, sessions := g.NewUnitID(), g.NewInspectionID(), g.NewSessionID()
		if !units.Valid() || !inspections.Valid() || !sessions.Valid() {
			t.Fatalf("an id is not a canonical lower-case version 7 uuid: %s %s %s", units, inspections, sessions)
		}
		for _, id := range []string{units.String(), inspections.String(), sessions.String()} {
			if !v7.MatchString(id) || seen[id] {
				t.Fatalf("%s is malformed or was minted twice", id)
			}
			seen[id] = true
		}
	}
}

func TestIDsOfLaterMillisecondsSortLater(t *testing.T) {
	var clock fixedClock
	g := system.NewIDGeneratorFrom(&clock, bytes.NewReader(bytes.Repeat([]byte{0}, 30)))
	clock.t = time.UnixMilli(1_800_000_000_000)
	first := g.NewUnitID()
	clock = fixedClock{t: time.UnixMilli(1_800_000_000_001)}
	second := g.NewUnitID()
	if first.String() >= second.String() {
		t.Fatalf("%s must sort before %s", first, second)
	}
}

func TestAnIDGeneratorWithoutEntropyPanics(t *testing.T) {
	for name, mint := range map[string]func(*system.IDGenerator){
		"unit":       func(g *system.IDGenerator) { g.NewUnitID() },
		"inspection": func(g *system.IDGenerator) { g.NewInspectionID() },
		"session":    func(g *system.IDGenerator) { g.NewSessionID() },
	} {
		t.Run(name, func(t *testing.T) {
			g := system.NewIDGeneratorFrom(fixedClock{time.Now()}, iotest.ErrReader(errors.New("no entropy")))
			defer func() {
				msg, _ := recover().(string)
				if want := "system: no entropy for a " + name + " id: no entropy"; msg != want {
					t.Fatalf("panic = %q, want %q", msg, want)
				}
			}()
			mint(g)
			t.Fatal("minting did not panic")
		})
	}
}
