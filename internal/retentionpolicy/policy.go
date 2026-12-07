// Package retentionpolicy validates raw-event retention before duration arithmetic.
package retentionpolicy

import "time"

// MaxHours is the largest whole-hour interval representable by time.Duration.
const MaxHours = int((1<<63 - 1) / int64(time.Hour))

// Duration rejects invalid intervals instead of wrapping to a shorter or
// negative duration that could cause premature deletion.
func Duration(hours int) (time.Duration, bool) {
	if hours <= 0 || hours > MaxHours {
		return 0, false
	}
	return time.Duration(hours) * time.Hour, true
}
