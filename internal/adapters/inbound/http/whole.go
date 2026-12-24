package http

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
)

// whole is a JSON number that holds a whole value. The schema type integer allows 2000, 2000.0 and 2e3, and client
// libraries differ in which they print (a float-typed language writes 2000.0), so every spelling of a whole value is
// the same number; a fraction, a string or a value beyond 2^53 is refused, and so is a null.
type whole int64

// maxExactFloat is the largest whole value a float64 holds exactly.
const maxExactFloat = 1 << 53

// UnmarshalJSON reads a whole number in any JSON spelling.
func (w *whole) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if n, err := strconv.ParseInt(string(b), 10, 64); err == nil {
		*w = whole(n)
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil || f != math.Trunc(f) || math.Abs(f) > maxExactFloat {
		return fmt.Errorf("%s is not a whole number", b)
	}
	*w = whole(f)
	return nil
}
