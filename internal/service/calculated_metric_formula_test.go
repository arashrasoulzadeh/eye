package service

import "testing"

func TestCalculatedMetricFormula(t *testing.T) {
	for _, tc := range []struct {
		op string
		a, b int64
		want float64
		defined bool
	}{
		{"sum",5,2,7,true},
		{"difference",2,5,-3,true},
		{"ratio",5,2,2.5,true},
		{"percent",2,5,40,true},
		{"ratio",5,0,0,false},
		{"percent",0,0,0,false},
	} {
		got := calculateMetric(tc.op, tc.a, tc.b)
		if (got != nil) != tc.defined || (got != nil && *got != tc.want) {
			t.Errorf("%s(%d,%d) = %v; want %g, defined=%t", tc.op, tc.a, tc.b, got, tc.want, tc.defined)
		}
	}
}
