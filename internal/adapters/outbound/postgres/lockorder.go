package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrLockOrder is returned by a locking read that would take a row lock out of the order of ADR 0004: the licence
// copy, then the unit, then the session, rows of one kind in ascending key. A unit of work that took locks in any
// other order could wait on another one that holds what it needs and waits for what it holds, and the database
// would kill one of them as a deadlock. The refusal is a programming error caught before the wait, in the unit of
// work that made it, and it rolls that unit back.
var ErrLockOrder = errors.New("a row lock was requested out of the lock order")

// lockRank is the place of a kind of row in the global lock order.
type lockRank int

const (
	// rankType is a type row. No command takes it together with a unit, a licence or a session: a type is locked
	// to register a unit or to change the type, and nothing after it needs another lock.
	rankType lockRank = iota
	// rankLicence is a licence copy row.
	rankLicence
	// rankUnit is a unit row.
	rankUnit
	// rankSession is a session row.
	rankSession
)

var rankNames = [...]string{"type", "licence", "unit", "session"}

type lockLogKey struct{}

// lockLog is the record of the row locks one unit of work holds: the highest rank taken and the last key of it.
type lockLog struct {
	mu      sync.Mutex
	rank    lockRank
	key     string
	started bool
}

// withLockLog returns ctx carrying an empty record, for the unit of work that owns the transaction.
func withLockLog(ctx context.Context) context.Context {
	return context.WithValue(ctx, lockLogKey{}, &lockLog{})
}

func logOf(ctx context.Context) *lockLog {
	l, _ := ctx.Value(lockLogKey{}).(*lockLog)
	return l
}

// beforeLock refuses a locking read of a rank lower than one the unit of work already holds. It runs before the
// statement, so the refused read never waits. Outside a unit of work there is no record: a statement that locks on
// its own holds the row only until it ends and cannot be part of a cycle.
func beforeLock(ctx context.Context, rank lockRank) error {
	l := logOf(ctx)
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started && rank < l.rank {
		return fmt.Errorf("%w: a %s lock after a %s lock", ErrLockOrder, rankNames[rank], rankNames[l.rank])
	}
	return nil
}

// afterLock records the row a locking read took, and refuses one that sorts before the last row of its rank: two
// units of work taking the same two rows in opposite order is the other way to a deadlock. A key is only known once
// the row is read (a unit is found by its code, a session by its unit), so this check runs after the statement.
func afterLock(ctx context.Context, rank lockRank, key string) error {
	l := logOf(ctx)
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started && rank == l.rank && key < l.key {
		return fmt.Errorf("%w: %s %q after %q", ErrLockOrder, rankNames[rank], key, l.key)
	}
	if !l.started || rank > l.rank || key > l.key {
		l.rank, l.key, l.started = rank, key, true
	}
	return nil
}
