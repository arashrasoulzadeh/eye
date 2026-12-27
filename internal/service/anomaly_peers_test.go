package service

import "testing"

func TestAnomalyPeersStayWithinTenantAndSnapshot(t *testing.T) {
	makeFinding := func(tenant, event string, bucket int64, score float64) Anomaly {
		return Anomaly{TenantID: tenant, EventName: event, ZScore: score, Evidence: &AnomalyEvidence{Latest: AnomalyBucket{Bucket: bucket, Count: 20}, Direction: "increase"}}
	}
	rows := []Anomaly{
		makeFinding("a", "target", 100, 5), makeFinding("a", "peer", 100, 7),
		makeFinding("b", "other-tenant", 100, 9), makeFinding("a", "older", 90, 8),
	}
	attachAnomalyPeers(rows)
	if len(rows[0].Evidence.Peers) != 1 || rows[0].Evidence.Peers[0].EventName != "peer" {
		t.Fatalf("unexpected peers: %+v", rows[0].Evidence.Peers)
	}
	if len(rows[2].Evidence.Peers) != 0 {
		t.Fatal("cross-tenant evidence")
	}
}

func TestAnomalyPeersAreBoundedAndDeterministic(t *testing.T) {
	rows := []Anomaly{}
	for _, name := range []string{"z", "c", "b", "a", "d", "e"} {
		rows = append(rows, Anomaly{TenantID: "a", EventName: name, ZScore: 3, Evidence: &AnomalyEvidence{Latest: AnomalyBucket{Bucket: 100}}})
	}
	attachAnomalyPeers(rows)
	peers := rows[0].Evidence.Peers
	if len(peers) != 3 || peers[0].EventName != "a" || peers[2].EventName != "c" {
		t.Fatalf("unexpected peers: %+v", peers)
	}
}
