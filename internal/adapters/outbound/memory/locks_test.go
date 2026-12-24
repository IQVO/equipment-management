package memory_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/memory"
)

// The twin records the locking reads of each unit of work in the order they were made, one group per unit of work, so
// a test can check the order a real database would need. Plain reads are not locks.
func TestLockOrdersRecordLockingReadsPerUnitOfWork(t *testing.T) {
	s := memory.NewStore()
	ctx := context.Background()
	unit, sess := memory.SeqUnitID(1), memory.SeqSessionID(1)
	_ = s.Do(ctx, func(ctx context.Context) error {
		_, _ = s.Licences().GetForShare(ctx, "A-1", "reach-truck")
		_, _ = s.Units().GetForUpdate(ctx, unit)
		_, _ = s.Units().Get(ctx, unit) // a plain read takes no lock
		_, _ = s.Sessions().GetForUpdate(ctx, sess)
		_, _ = s.Types().GetForShare(ctx, "cart")
		_, _ = s.Types().GetForUpdate(ctx, "cart")
		return nil
	})
	_ = s.Do(ctx, func(context.Context) error { return errors.New("a failed unit of work still held its locks") })
	_, _ = s.Licences().GetForUpdate(ctx, "A-1", "reach-truck") // outside a unit of work: a group of its own
	got := s.LockOrders()
	want := [][]memory.Lock{
		{
			{Rank: memory.RankLicence, Key: "A-1/reach-truck", Kind: "share"}, {Rank: memory.RankUnit, Key: unit.String(), Kind: "update"},
			{Rank: memory.RankType, Key: "cart", Kind: "share"}, {Rank: memory.RankType, Key: "cart", Kind: "update"},
		},
		{{Rank: memory.RankLicence, Key: "A-1/reach-truck", Kind: "update"}},
	}
	// A session that does not exist is not locked.
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LockOrders = %+v, want %+v", got, want)
	}
	got[0][0].Key = "changed"
	if s.LockOrders()[0][0].Key == "changed" {
		t.Fatal("LockOrders returned the store's own slice")
	}
	s.ResetLockOrders()
	if len(s.LockOrders()) != 0 {
		t.Fatal("ResetLockOrders left groups")
	}
}
