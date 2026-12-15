package service

import (
	"reflect"
	"testing"
)

func TestBuildAnomalyEvidenceUsesExactOrderedBaseline(t *testing.T) {
	// Database fetches newest first. Evidence must display oldest first
	// without mutating the rows used to compute the finding.
	rows := []MetricSample{
		{TenantID:"t1", EventName:"click", Bucket:400, Count:90},
		{TenantID:"t1", EventName:"click", Bucket:300, Count:11},
		{TenantID:"t1", EventName:"click", Bucket:200, Count:9},
		{TenantID:"t1", EventName:"click", Bucket:100, Count:10},
	}
	before := append([]MetricSample(nil), rows...)
	got, flagged := anomalyFromSamples(rows, 3, 3.0)
	if !flagged || got.TenantID != "t1" || got.EventName != "click" || got.Count != 90 || got.Mean != 10 {
		t.Fatalf("unexpected anomaly: %+v, flagged=%t", got, flagged)
	}
	want := &AnomalyEvidence{Latest: AnomalyBucket{Bucket:400, Count:90},
		Baseline: []AnomalyBucket{{Bucket:100, Count:10}, {Bucket:200, Count:9}, {Bucket:300, Count:11}},
		Threshold:3.0, Direction:"increase"}
	if !reflect.DeepEqual(got.Evidence, want) { t.Fatalf("evidence=%+v want=%+v", got.Evidence, want) }
	if !reflect.DeepEqual(rows, before) { t.Fatal("sample input mutated") }
}

func TestBuildAnomalyEvidenceDistinguishesFlatBaselineDrop(t *testing.T) {
	rows := []MetricSample{{Bucket:300, Count:0}, {Bucket:200, Count:10}, {Bucket:100, Count:10}}
	got, flagged := anomalyFromSamples(rows, 2, 3)
	if !flagged || got.Evidence == nil || got.Evidence.Direction != "decrease" || got.StdDev != 0 || got.ZScore >= 0 {
		t.Fatalf("unexpected flat-baseline result: %+v, flagged=%t", got, flagged)
	}
}

func TestBuildAnomalyEvidenceNeverReportsInsufficientOrUnflaggedHistory(t *testing.T) {
	for _, rows := range [][]MetricSample{nil, {{Count:500}, {Count:10}}, {{Count:10}, {Count:10}, {Count:10}}} {
		got, flagged := anomalyFromSamples(rows, 2, 3)
		if flagged || got.Evidence != nil { t.Fatalf("unexpected finding: %+v", got) }
	}
	// A non-flat downward change is not newly flagged; preserve the
	// detector's existing one-sided threshold semantics.
	rows := []MetricSample{{Count:0}, {Count:9}, {Count:11}}
	if _, flagged := anomalyFromSamples(rows, 2, 3); flagged { t.Fatal("changed established detector semantics") }
}
