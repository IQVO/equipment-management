package shared

import "time"

// Version is the optimistic-concurrency counter of an aggregate.
type Version int64

// Next returns the following version.
func (v Version) Next() Version { return v + 1 }

// Clock tells the time. The domain never reads it: every command takes `now` as an argument, and the
// application reads a Clock to supply it.
type Clock interface {
	// Now returns the current instant.
	Now() time.Time
}
