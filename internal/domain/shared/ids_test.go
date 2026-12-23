package shared_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// idParser is the shape of the three UUID v7 id parsers.
type idParser struct {
	name    string
	parse   func(string) (string, error)
	valid   func(string) bool
	errWant error
}

func idParsers() []idParser {
	return []idParser{
		{"UnitID", func(s string) (string, error) { v, err := shared.NewUnitID(s); return v.String(), err }, func(s string) bool { return shared.UnitID(s).Valid() }, shared.ErrInvalidUnitID},
		{"SessionID", func(s string) (string, error) { v, err := shared.NewSessionID(s); return v.String(), err }, func(s string) bool { return shared.SessionID(s).Valid() }, shared.ErrInvalidSessionID},
		{"InspectionID", func(s string) (string, error) { v, err := shared.NewInspectionID(s); return v.String(), err }, func(s string) bool { return shared.InspectionID(s).Valid() }, shared.ErrInvalidInspectionID},
	}
}

func replaceAt(s string, i int, c byte) string { return s[:i] + string(c) + s[i+1:] }

func badUUIDs() map[string]string {
	bad := map[string]string{
		"empty":            "",
		"upper case":       strings.ToUpper(validUUID),
		"version 4":        replaceAt(validUUID, 14, '4'),
		"version 8":        replaceAt(validUUID, 14, '8'),
		"variant c":        replaceAt(validUUID, 19, 'c'),
		"variant 7":        replaceAt(validUUID, 19, '7'),
		"short":            validUUID[:35],
		"long":             validUUID + "0",
		"no hyphens":       strings.ReplaceAll(validUUID, "-", ""),
		"non hex":          replaceAt(validUUID, 0, 'g'),
		"non hex at end":   replaceAt(validUUID, 35, 'z'),
		"braces":           "{" + validUUID[:34] + "}",
		"trailing newline": validUUID[:35] + "\n",
		"invalid utf-8":    "\xff" + validUUID[1:],
	}
	for _, i := range []int{8, 13, 18, 23} {
		bad["hyphen "+string(rune('0'+i/10))+string(rune('0'+i%10))+" replaced"] = replaceAt(validUUID, i, 'a')
	}
	return bad
}

func TestIDParsers(t *testing.T) {
	for _, p := range idParsers() {
		t.Run(p.name, func(t *testing.T) {
			for _, in := range []string{validUUID, "00000000-0000-7000-8000-000000000000", "ffffffff-ffff-7fff-bfff-ffffffffffff", replaceAt(validUUID, 19, '9'), replaceAt(validUUID, 19, 'a'), replaceAt(validUUID, 19, 'b')} {
				got, err := p.parse(in)
				if err != nil || got != in || !p.valid(in) {
					t.Errorf("%s(%q) = %q, %v; want it accepted", p.name, in, got, err)
				}
			}
			for name, in := range badUUIDs() {
				got, err := p.parse(in)
				if !errors.Is(err, p.errWant) || got != "" || p.valid(in) {
					t.Errorf("%s: %s(%q) = %q, %v; want %v", name, p.name, in, got, err, p.errWant)
				}
			}
		})
	}
}

func TestVersionNext(t *testing.T) {
	if got := shared.Version(0).Next(); got != 1 {
		t.Fatalf("Version(0).Next() = %d", got)
	}
	if got := shared.Version(41).Next(); got != 42 {
		t.Fatalf("Version(41).Next() = %d", got)
	}
}

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

func TestClockIsAnInterfaceAnythingCanSatisfy(t *testing.T) {
	at := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	var c shared.Clock = fixedClock(at)
	if !c.Now().Equal(at) {
		t.Fatalf("Now() = %v", c.Now())
	}
}
