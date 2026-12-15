package service

import (
	"math"
	"testing"
)

func TestBehaviorDriftNormalizesPopulationsAndIncludesMissingSegments(t *testing.T) {
	for _, c := range []struct {
		name     string
		baseline string
		profiles int64
		segments map[string]int64
		want     float64
	}{
		{"stable doubled population", `{"profiles":10,"segments":{"buyer":5}}`, 20, map[string]int64{"buyer": 10}, 0},
		{"stable smaller population", `{"profiles":10,"segments":{"buyer":5}}`, 2, map[string]int64{"buyer": 1}, 0},
		{"disappeared segment", `{"profiles":10,"segments":{"buyer":5}}`, 10, map[string]int64{}, .5},
		{"new segment", `{"profiles":10,"segments":{}}`, 10, map[string]int64{"buyer": 4}, .4},
		{"union and cap", `{"profiles":10,"segments":{"buyer":10}}`, 10, map[string]int64{"other": 10}, 1},
		{"empty segments", `{"profiles":10,"segments":{}}`, 20, map[string]int64{}, 0},
		{"overlapping segments", `{"profiles":10,"segments":{"buyer":5,"returning":7}}`, 20, map[string]int64{"buyer": 8, "returning": 12}, .2},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := calculateBehaviorDrift(c.baseline, c.profiles, c.segments)
			if !ok || math.Abs(got-c.want) > 1e-12 {
				t.Fatalf("score=%v available=%t want=%v", got, ok, c.want)
			}
		})
	}
}

func TestBehaviorDriftRejectsUnavailableOrInvalidEvidence(t *testing.T) {
	for _, raw := range []string{`bad`, `{}`, `{"segments":{}}`, `{"profiles":0,"segments":{}}`, `{"profiles":10}`, `{"profiles":10,"segments":null}`, `{"profiles":10,"segments":{"buyer":null}}`, `{"profiles":10,"segments":{"buyer":11}}`, `{"profiles":10,"segments":{"buyer":-1}}`, `{"profiles":10,"segments":{"buyer":0.5}}`} {
		if score, ok := calculateBehaviorDrift(raw, 10, map[string]int64{}); ok || score != 0 {
			t.Fatalf("invalid baseline %s accepted: %v %t", raw, score, ok)
		}
	}
	raw := `{"profiles":10,"segments":{"buyer":5}}`
	for _, profiles := range []int64{0, -1} {
		if _, ok := calculateBehaviorDrift(raw, profiles, nil); ok {
			t.Fatalf("accepted population %d", profiles)
		}
	}
	for _, counts := range []map[string]int64{{"buyer": -1}, {"buyer": 11}} {
		if _, ok := calculateBehaviorDrift(raw, 10, counts); ok {
			t.Fatalf("accepted current counts %v", counts)
		}
	}
}

func TestBehaviorProfileTagsCountsEachSegmentOnce(t *testing.T) {
	tags, ok := behaviorProfileTags(`["buyer","buyer","returning"]`)
	if !ok || len(tags) != 2 || !tags["buyer"] || !tags["returning"] {
		t.Fatalf("unexpected tags: %v valid=%t", tags, ok)
	}
	for _, raw := range []string{"", "null", "[]"} {
		if tags, ok := behaviorProfileTags(raw); !ok || len(tags) != 0 {
			t.Fatalf("empty tags %q rejected: %v %t", raw, tags, ok)
		}
	}
	for _, raw := range []string{"malformed", `{"buyer":true}`, `[""]`, `[null]`, `[1]`} {
		if _, ok := behaviorProfileTags(raw); ok {
			t.Fatalf("invalid tags %q accepted", raw)
		}
	}
}
