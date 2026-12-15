package service

import (
	"encoding/json"
	"math"
	"sort"
)

const behaviorDriftMethod = "segment_prevalence_l1_capped"

// calculateBehaviorDrift compares per-profile prevalence, not raw counts.
// Tags can overlap, so the sum of absolute differences is capped at one;
// it is an operational drift indicator, not a probability or a test of significance.
func calculateBehaviorDrift(raw string, profiles int64, current map[string]int64) (float64, bool) {
	var baseline struct {
		Profiles int64             `json:"profiles"`
		Segments map[string]*int64 `json:"segments"`
	}
	if profiles <= 0 || json.Unmarshal([]byte(raw), &baseline) != nil || baseline.Profiles <= 0 || baseline.Segments == nil {
		return 0, false
	}
	tags := make([]string, 0, len(baseline.Segments)+len(current))
	for tag, count := range baseline.Segments {
		if count == nil || *count < 0 || *count > baseline.Profiles {
			return 0, false
		}
		tags = append(tags, tag)
	}
	for tag, count := range current {
		if count < 0 || count > profiles {
			return 0, false
		}
		if _, ok := baseline.Segments[tag]; !ok {
			tags = append(tags, tag)
		}
	}
	// Accumulate in a deterministic order, including disappeared tags.
	sort.Strings(tags)
	var drift float64
	for _, tag := range tags {
		expected := 0.0
		if count := baseline.Segments[tag]; count != nil {
			expected = float64(*count) / float64(baseline.Profiles)
		}
		drift += math.Abs(float64(current[tag])/float64(profiles) - expected)
	}
	return math.Min(1, drift), true
}

// A profile contributes at most once to each segment. Empty stored tags
// are accepted for legacy snapshots; malformed JSON is not evidence.
func behaviorProfileTags(raw string) (map[string]bool, bool) {
	var tags []string
	if raw != "" && json.Unmarshal([]byte(raw), &tags) != nil {
		return nil, false
	}
	unique := make(map[string]bool, len(tags))
	for _, tag := range tags {
		if tag == "" {
			return nil, false
		}
		unique[tag] = true
	}
	return unique, true
}
