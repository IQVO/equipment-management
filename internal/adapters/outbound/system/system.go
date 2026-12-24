// Package system holds the outbound adapters that talk to the host itself: the wall clock and the identifier
// generator. Unlike the in-memory twin, this package belongs in a runtime binary.
package system

import (
	"crypto/rand"
	"fmt"
	"io"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Clock is the real ports.Clock: the wall clock in UTC at microsecond precision. The Postgres adapter stores
// microseconds (ADR 0008 decision 2), so an instant a command stamps on an aggregate must not be finer, or the value
// the command answered would differ from the one read back.
type Clock struct{}

// Now returns the current time in UTC, truncated to the microsecond.
func (Clock) Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// IDGenerator is the real ports.IDGenerator: it mints UUIDv7 identifiers (RFC 9562) from the clock and a source of
// random bytes. The zero value is not usable, build one with NewIDGenerator.
type IDGenerator struct {
	clock ports.Clock
	rand  io.Reader
}

// NewIDGenerator returns a generator on the real clock and crypto/rand.
func NewIDGenerator() *IDGenerator { return NewIDGeneratorFrom(Clock{}, rand.Reader) }

// NewIDGeneratorFrom returns a generator on the given clock and source of random bytes.
func NewIDGeneratorFrom(clock ports.Clock, random io.Reader) *IDGenerator {
	return &IDGenerator{clock: clock, rand: random}
}

const (
	uuidBytes      = 16
	timestampBytes = 6
)

// NewUnitID returns a new unit id.
func (g *IDGenerator) NewUnitID() shared.UnitID { return shared.UnitID(g.mint("unit")) }

// NewInspectionID returns a new inspection id.
func (g *IDGenerator) NewInspectionID() shared.InspectionID {
	return shared.InspectionID(g.mint("inspection"))
}

// NewSessionID returns a new session id.
func (g *IDGenerator) NewSessionID() shared.SessionID { return shared.SessionID(g.mint("session")) }

// mint returns a new canonical lower-case UUIDv7: 48 bits of Unix time in milliseconds, the version 7 nibble, 74
// random bits and the RFC 4122 variant. Ids minted in different milliseconds sort in time order. A source of random
// bytes that fails makes the generator panic, because no id can be minted without entropy and a duplicate must never
// be handed out.
func (g *IDGenerator) mint(what string) string {
	var b [uuidBytes]byte
	if _, err := io.ReadFull(g.rand, b[timestampBytes:]); err != nil {
		panic(fmt.Sprintf("system: no entropy for a %s id: %v", what, err))
	}
	ms := uint64(g.clock.Now().UnixMilli())
	for i := 0; i < timestampBytes; i++ {
		b[i] = byte((ms >> (8 * (timestampBytes - 1 - i))) & 0xff)
	}
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
