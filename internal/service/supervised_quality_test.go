package service

import (
	"math"
	"testing"
)

func TestSupervisedQualityUsesObservedOutcomesPerBin(t *testing.T) {
	var q supervisedQualityAccumulator
	for i := 0; i < 9; i++ {
		if !q.add(.9, true) {
			t.Fatal("valid score rejected")
		}
	}
	q.add(.9, false)
	result, ok := q.result()
	if !ok || result.Samples != 10 || math.Abs(result.Brier-.09) > 1e-12 || math.Abs(result.ECE) > 1e-12 || math.Abs(result.Accuracy-.9) > 1e-12 || math.Abs(result.Precision-.9) > 1e-12 || result.Recall != 1 || math.Abs(result.F1-18.0/19) > 1e-12 {
		t.Fatalf("unexpected result: %+v available=%t", result, ok)
	}
}

func TestSupervisedQualityWeightsBinsAndHandlesEndpoints(t *testing.T) {
	var q supervisedQualityAccumulator
	for _, sample := range []struct {
		p      float64
		actual bool
	}{{0, false}, {1, true}, {.2, true}, {.2, false}, {.8, false}} {
		q.add(sample.p, sample.actual)
	}
	result, ok := q.result()
	// Brier = (0 + 0 + .64 + .04 + .64)/5; ECE = (2*.3 + .8)/5.
	if !ok || result.Samples != 5 || math.Abs(result.Brier-.264) > 1e-12 || math.Abs(result.ECE-.28) > 1e-12 || math.Abs(result.Accuracy-.6) > 1e-12 || result.Precision != .5 || result.Recall != .5 || result.F1 != .5 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestSupervisedQualityRejectsInvalidScoresAndEmptyEvaluation(t *testing.T) {
	var q supervisedQualityAccumulator
	if _, ok := q.result(); ok {
		t.Fatal("empty evaluation is not evidence")
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -.1, 1.1} {
		if q.add(bad, true) {
			t.Fatalf("accepted %v", bad)
		}
	}
	if _, ok := q.result(); ok {
		t.Fatal("invalid scores counted")
	}
	q.add(0, false)
	r, ok := q.result()
	if !ok || r.Samples != 1 || r.Brier != 0 || r.ECE != 0 || r.Accuracy != 1 || r.Precision != 0 || r.Recall != 0 || r.F1 != 0 {
		t.Fatalf("unexpected result: %+v", r)
	}
}
