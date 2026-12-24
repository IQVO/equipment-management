package memory

import "context"

// Rank is the place of a row kind in the global lock order of ADR 0004: a type (never held together with a unit), then
// the licence copy, then the unit, then the session.
type Rank int

const (
	// RankType is a type row. No command takes it while holding a unit or later.
	RankType Rank = iota
	// RankLicence is a licence copy row.
	RankLicence
	// RankUnit is a unit row.
	RankUnit
	// RankSession is a session row.
	RankSession
)

// Lock is one locking read: the rank of the row kind, the key of the row and whether it was locked for "update" or
// "share".
type Lock struct {
	Rank Rank
	Key  string
	Kind string
}

// lockLog records, per unit of work, the locking reads in the order they were made. The twin holds the whole store
// for a unit of work, so it cannot deadlock; the log lets a test check the order a real database would need. It is
// not part of the state a rollback restores.
type lockLog struct {
	open   []Lock
	groups [][]Lock
}

// noteLock records a locking read. The caller holds the store.
func (l *lockLog) noteLock(ctx context.Context, lock Lock) {
	if ctx.Value(txKey{}) != nil {
		l.open = append(l.open, lock)
		return
	}
	l.groups = append(l.groups, []Lock{lock})
}

// closeGroup files the locking reads of the unit of work that ended.
func (l *lockLog) closeGroup() {
	if len(l.open) > 0 {
		l.groups = append(l.groups, l.open)
	}
	l.open = nil
}

// LockOrders returns the locking reads made so far, one slice per unit of work in the order they ended (a locking
// read made outside a unit of work is a group of its own), each slice in the order the reads were made.
func (s *Store) LockOrders() [][]Lock {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]Lock, len(s.groups))
	for i, g := range s.groups {
		out[i] = append([]Lock(nil), g...)
	}
	return out
}

// ResetLockOrders forgets the locking reads recorded so far.
func (s *Store) ResetLockOrders() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.groups = nil
}
