package service

import "sort"

type journeyEvent struct{ SessionID, EventName string }
type JourneyBranch struct {
	EventName string `json:"event_name"`
	Sessions  int    `json:"sessions"`
}
type JourneyResult struct {
	Sessions int             `json:"sessions"`
	Ended    int             `json:"ended"`
	Other    int             `json:"other"`
	Branches []JourneyBranch `json:"branches"`
}

// Rows must be grouped by session and ordered by client timestamp and event ID.
func summarizeJourney(rows []journeyEvent, prefix []string, limit int) JourneyResult {
	result := JourneyResult{Branches: []JourneyBranch{}}
	counts := make(map[string]int)
	for i := 0; i < len(rows); {
		j := i + 1
		for j < len(rows) && rows[j].SessionID == rows[i].SessionID {
			j++
		}
		if j-i >= len(prefix) {
			matched := true
			for k, name := range prefix {
				if rows[i+k].EventName != name {
					matched = false
					break
				}
			}
			if matched {
				result.Sessions++
				if i+len(prefix) == j {
					result.Ended++
				} else {
					counts[rows[i+len(prefix)].EventName]++
				}
			}
		}
		i = j
	}
	for name, count := range counts {
		result.Branches = append(result.Branches, JourneyBranch{name, count})
	}
	sort.Slice(result.Branches, func(i, j int) bool {
		a, b := result.Branches[i], result.Branches[j]
		if a.Sessions != b.Sessions {
			return a.Sessions > b.Sessions
		}
		return a.EventName < b.EventName
	})
	for _, branch := range result.Branches[min(limit, len(result.Branches)):] {
		result.Other += branch.Sessions
	}
	result.Branches = result.Branches[:min(limit, len(result.Branches))]
	return result
}
