package memory_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

var (
	_ ports.TypeRepo        = memory.NewStore().Types()
	_ ports.UnitRepo        = memory.NewStore().Units()
	_ ports.TemplateRepo    = memory.NewStore().Templates()
	_ ports.InspectionRepo  = memory.NewStore().Inspections()
	_ ports.PolicyRepo      = memory.NewStore().Policies()
	_ ports.SessionRepo     = memory.NewStore().Sessions()
	_ ports.LicenceRepo     = memory.NewStore().Licences()
	_ ports.LicenceFeed     = memory.NewStore().Feed()
	_ ports.ProcessedEvents = memory.NewStore().Processed()
	_ ports.UnitOfWork      = memory.NewStore()
	_ ports.EventSink       = memory.NewStore()
	_ ports.Clock           = memory.NewFixedClock(time.Time{})
	_ ports.IDGenerator     = memory.NewSeqIds()
)

func TestFixedClockMovesOnlyWhenTold(t *testing.T) {
	start := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	c := memory.NewFixedClock(start)
	first, second := c.Now(), c.Now()
	if !first.Equal(start) || !second.Equal(start) {
		t.Fatalf("Now() moved by itself: %v, %v", first, second)
	}
	c.Advance(90 * time.Minute)
	if want := start.Add(90 * time.Minute); !c.Now().Equal(want) {
		t.Fatalf("after Advance, Now() = %v, want %v", c.Now(), want)
	}
	c.Set(start)
	if !c.Now().Equal(start) {
		t.Fatalf("after Set, Now() = %v", c.Now())
	}
}

// Session ids count apart from the other kinds, are valid and predictable.
func TestSeqSessionIDsAreValidDistinctAndPredictable(t *testing.T) {
	g := memory.NewSeqIds()
	u1, i1 := g.NewUnitID(), g.NewInspectionID()
	s1, s2 := g.NewSessionID(), g.NewSessionID()
	if s1 != memory.SeqSessionID(1) || s2 != memory.SeqSessionID(2) || g.MintedSessions() != 2 {
		t.Fatalf("session ids = %s, %s, minted %d", s1, s2, g.MintedSessions())
	}
	if !s1.Valid() || s1.String() == i1.String() || s1.String() == u1.String() {
		t.Fatalf("a session id must be valid and differ from the other kinds: %s", s1)
	}
}

func TestSeqIDsAreValidDistinctAndPredictable(t *testing.T) {
	g := memory.NewSeqIds()
	u1, u2, i1 := g.NewUnitID(), g.NewUnitID(), g.NewInspectionID()
	if u1 != memory.SeqUnitID(1) || u2 != memory.SeqUnitID(2) || i1 != memory.SeqInspectionID(1) {
		t.Fatalf("ids = %s, %s, %s", u1, u2, i1)
	}
	if units, inspections := g.Minted(); units != 2 || inspections != 1 {
		t.Fatalf("minted %d units and %d inspections", units, inspections)
	}
	if !u1.Valid() || !u2.Valid() || !i1.Valid() || u1 == u2 || u1.String() == i1.String() {
		t.Fatalf("ids must be valid and distinct: %s %s %s", u1, u2, i1)
	}
	if got, want := memory.SeqUnitID(255).String(), "0194f3c2-7b1a-7c3e-8a5d-0000000000ff"; got != want {
		t.Fatalf("SeqUnitID(255) = %s, want %s", got, want)
	}
}

// The slice Appended returns is a copy: changing it changes nothing in the store.
func TestAppendedReturnsACopy(t *testing.T) {
	s := memory.NewStore()
	if err := s.Append(context.Background(), equipment.TypeDefined{}); err != nil {
		t.Fatal(err)
	}
	got := s.Appended()
	got[0] = equipment.UnitRegistered{}
	if names := s.EventNames(); !reflect.DeepEqual(names, []string{"TypeDefined"}) {
		t.Fatalf("the store changed through the returned slice: %v", names)
	}
}

// A unit of work that fails leaves the store as it was even when it failed on a later step.
func TestFailedUnitOfWorkReturnsItsOwnError(t *testing.T) {
	s := memory.NewStore()
	boom := errors.New("boom")
	if err := s.Do(context.Background(), func(ctx context.Context) error { return s.Append(ctx, equipment.TypeDefined{}) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Do(context.Background(), func(context.Context) error { return boom }); err != boom {
		t.Fatalf("Do = %v, want the very error fn returned", err)
	}
	if len(s.Appended()) != 1 {
		t.Fatalf("events = %v", s.EventNames())
	}
}
