package memory

import (
	"fmt"
	"sync"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// FixedClock is a ports.Clock a test moves by hand.
type FixedClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFixedClock returns a clock that reads t until it is moved.
func NewFixedClock(t time.Time) *FixedClock { return &FixedClock{now: t} }

// Now returns the time the clock was set to.
func (c *FixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to t.
func (c *FixedClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// Advance moves the clock forward by d.
func (c *FixedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// SeqIds is a ports.IDGenerator that mints 1, 2, 3, ... as lower-case version 7 UUIDs, so a test can predict every
// id. Unit, inspection and session ids count separately and never collide: their UUIDs differ in the variant nibble.
type SeqIds struct {
	mu          sync.Mutex
	units       int
	inspections int
	sessions    int
}

// NewSeqIds returns a generator whose first unit id is SeqUnitID(1) and first inspection id SeqInspectionID(1).
func NewSeqIds() *SeqIds { return &SeqIds{} }

// SeqUnitID returns the n-th unit id a SeqIds mints.
func SeqUnitID(n int) shared.UnitID {
	return shared.UnitID(fmt.Sprintf("0194f3c2-7b1a-7c3e-8a5d-%012x", n))
}

// SeqInspectionID returns the n-th inspection id a SeqIds mints.
func SeqInspectionID(n int) shared.InspectionID {
	return shared.InspectionID(fmt.Sprintf("0194f3c2-7b1a-7c3e-9a5d-%012x", n))
}

// SeqSessionID returns the n-th session id a SeqIds mints.
func SeqSessionID(n int) shared.SessionID {
	return shared.SessionID(fmt.Sprintf("0194f3c2-7b1a-7c3e-aa5d-%012x", n))
}

// NewSessionID returns the next session id.
func (g *SeqIds) NewSessionID() shared.SessionID {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sessions++
	return SeqSessionID(g.sessions)
}

// MintedSessions returns how many session ids were minted.
func (g *SeqIds) MintedSessions() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sessions
}

// NewUnitID returns the next unit id.
func (g *SeqIds) NewUnitID() shared.UnitID {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.units++
	return SeqUnitID(g.units)
}

// NewInspectionID returns the next inspection id.
func (g *SeqIds) NewInspectionID() shared.InspectionID {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.inspections++
	return SeqInspectionID(g.inspections)
}

// Minted returns how many unit ids and how many inspection ids were minted.
func (g *SeqIds) Minted() (units, inspections int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.units, g.inspections
}
