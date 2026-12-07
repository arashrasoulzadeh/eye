package retentionpolicy

import (
	"testing"
	"time"
)

func TestDurationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		hours int
		valid bool
	}{
		{-1, false}, {0, false}, {1, true}, {720, true},
		{2562047, true}, {2562048, false}, {5124096, false},
	} {
		d, ok := Duration(tc.hours)
		if ok != tc.valid || (!ok && d != 0) || (ok && (d <= 0 || int64(d)/int64(time.Hour) != int64(tc.hours))) {
			t.Errorf("Duration(%d) = %v, %v; valid = %v", tc.hours, d, ok, tc.valid)
		}
	}
}
