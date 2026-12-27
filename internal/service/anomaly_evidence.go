package service

import (
	"math"
	"sort"
)

// MetricSample is one periodic, per-bucket snapshot of how many events a
// (tenant, event_name) pair received — the delta of the Phase 7
// AggregateCount running total since the previous sample. AggregateCount
// itself is a lifetime total (see its doc comment), so a rolling window of
// recent *deltas* needs its own small table; this is that table.
type MetricSample struct {
	TenantID   string `gorm:"primaryKey"`
	EventName  string `gorm:"primaryKey"`
	Bucket     int64  `gorm:"primaryKey"` // unix seconds, truncated to the sampling interval
	Count      int64  // delta since the previous sample, i.e. this bucket's count
	Cumulative int64  // the AggregateCount total this sample was taken against
}

// Anomaly describes one (tenant, event_name) pair whose latest sampled
// bucket is statistically unusual relative to its own recent history.
type Anomaly struct {
	TenantID  string           `json:"tenant_id"`
	EventName string           `json:"event_name"`
	Count     int64            `json:"count"`
	Mean      float64          `json:"mean"`
	StdDev    float64          `json:"stddev"`
	ZScore    float64          `json:"z_score"`
	Evidence  *AnomalyEvidence `json:"evidence,omitempty"`
}

// DetectZScore is the pure, DB-free statistical core: given a history of
// prior bucket counts (oldest first) and the latest bucket's count, it
// reports whether latest is more than threshold standard deviations above
// the mean of history. Needs at least 2 history points to compute a
// meaningful stddev; with fewer, it never flags (insufficient history, not a
// false positive).
func DetectZScore(history []int64, latest int64, threshold float64) (anomalous bool, mean, stddev, z float64) {
	if len(history) < 2 {
		return false, 0, 0, 0
	}
	var sum float64
	for _, h := range history {
		sum += float64(h)
	}
	mean = sum / float64(len(history))
	var variance float64
	for _, h := range history {
		d := float64(h) - mean
		variance += d * d
	}
	variance /= float64(len(history))
	stddev = math.Sqrt(variance)
	if stddev == 0 {
		// A latest value different from an otherwise perfectly flat history
		// is an enormous number of stddevs away; report it as such without
		// an actual +Inf (not JSON-representable — encoding/json errors out
		// on it, which would otherwise silently empty the /anomalies
		// response body) by substituting a tiny epsilon for the zero stddev.
		if float64(latest) != mean {
			const epsilon = 1e-9
			return true, mean, 0, (float64(latest) - mean) / epsilon
		}
		return false, mean, 0, 0
	}
	z = (float64(latest) - mean) / stddev
	return z > threshold, mean, stddev, z
}

// AnomalyBucket records an aggregate snapshot time (Unix seconds), not an
// event timestamp. Only counts from the finding's tenant and event are used.
type AnomalyBucket struct {
	Bucket int64 `json:"bucket"`
	Count  int64 `json:"count"`
}

type AnomalyPeer struct {
	EventName string  `json:"event_name"`
	ZScore    float64 `json:"z_score"`
	Direction string  `json:"direction"`
}

type AnomalyEvidence struct {
	Peers     []AnomalyPeer   `json:"peers,omitempty"`
	Latest    AnomalyBucket   `json:"latest"`
	Baseline  []AnomalyBucket `json:"baseline"`
	Threshold float64         `json:"threshold"`
	Direction string          `json:"direction"`
}

// anomalyFromSamples takes newest-first samples from one tenant/event pair.
// Its evidence is the same rolling baseline used for detection, not a causal
// attribution or a calibrated probability. Preserve the existing z-score
// decision, including the flat-baseline special case.
func anomalyFromSamples(samples []MetricSample, window int, threshold float64) (Anomaly, bool) {
	if window < 2 || window >= len(samples) {
		return Anomaly{}, false
	}
	latest := samples[0]
	history := make([]int64, 0, window)
	baseline := make([]AnomalyBucket, 0, window)
	for i := window; i > 0; i-- {
		sample := samples[i]
		history = append(history, sample.Count)
		baseline = append(baseline, AnomalyBucket{Bucket: sample.Bucket, Count: sample.Count})
	}
	flagged, mean, stddev, z := DetectZScore(history, latest.Count, threshold)
	if !flagged {
		return Anomaly{}, false
	}
	direction := "increase"
	if float64(latest.Count) < mean {
		direction = "decrease"
	}
	return Anomaly{
		TenantID: latest.TenantID, EventName: latest.EventName, Count: latest.Count,
		Mean: mean, StdDev: stddev, ZScore: z,
		Evidence: &AnomalyEvidence{Latest: AnomalyBucket{Bucket: latest.Bucket, Count: latest.Count},
			Baseline: baseline, Threshold: threshold, Direction: direction},
	}, true
}

// attachAnomalyPeers adds bounded, contemporaneous findings from the same
// tenant. Co-occurrence is evidence for investigation, not causal attribution.
func attachAnomalyPeers(rows []Anomaly) {
	type groupKey struct {
		tenant string
		bucket int64
	}
	groups := make(map[groupKey][]int)
	for i, row := range rows {
		if row.Evidence != nil && row.Evidence.Latest.Bucket > 0 {
			key := groupKey{row.TenantID, row.Evidence.Latest.Bucket}
			groups[key] = append(groups[key], i)
		}
	}
	for _, indices := range groups {
		sort.Slice(indices, func(i, j int) bool {
			a, b := rows[indices[i]], rows[indices[j]]
			if math.Abs(a.ZScore) == math.Abs(b.ZScore) {
				return a.EventName < b.EventName
			}
			return math.Abs(a.ZScore) > math.Abs(b.ZScore)
		})
		for _, index := range indices {
			evidence := rows[index].Evidence
			evidence.Peers = nil
			for _, other := range indices {
				if other == index || rows[other].EventName == rows[index].EventName {
					continue
				}
				peer := rows[other]
				evidence.Peers = append(evidence.Peers, AnomalyPeer{peer.EventName, peer.ZScore, peer.Evidence.Direction})
				if len(evidence.Peers) == 3 {
					break
				}
			}
		}
	}
}
