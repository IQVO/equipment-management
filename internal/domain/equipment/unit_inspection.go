package equipment

import "time"

// RecordPass applies a passed pre-use inspection to the unit.
func (u *Unit) RecordPass(now time.Time) error { return ErrIllegalTransition }

// RecordFail applies a failed pre-use inspection to the unit.
func (u *Unit) RecordFail(now time.Time) error { return ErrIllegalTransition }
