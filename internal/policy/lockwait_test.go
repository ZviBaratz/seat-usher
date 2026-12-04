package policy

import (
	"math"
	"testing"
	"time"
)

// A lock wait of more seconds than a duration can hold used to wrap: 36893488148 s became about
// half a second, and 10000000000 s a wait with no end.
func TestALockWaitNoDurationCanHoldIsHeldAtTheLongestOne(t *testing.T) {
	longestWait := time.Duration(maxLockWaitSeconds) * time.Second
	rows := []struct {
		name    string
		seconds int64
		want    time.Duration
	}{
		{"the default", 2, 2 * time.Second},
		{"no wait at all", 0, 0},
		{"the longest wait a duration holds", maxLockWaitSeconds, longestWait},
		{"one second more than that", maxLockWaitSeconds + 1, longestWait},
		{"a wait that used to wrap to half a second", 36893488148, longestWait},
		{"a wait that used to wrap to below zero", 10000000000, longestWait},
		{"the largest number a knob can hold", math.MaxInt64, longestWait},
	}
	for _, row := range rows {
		if got := lockWait(row.seconds); got != row.want {
			t.Errorf("%s: a wait of %d s is %v, want %v", row.name, row.seconds, got, row.want)
		}
	}
	for _, seconds := range []int64{-1, -5, -10000000000, math.MinInt64} {
		if got := lockWait(seconds); got >= 0 {
			t.Errorf("a wait of %d s is %v, want a negative one: a wait with no end", seconds, got)
		}
	}
}
