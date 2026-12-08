package service

import (
	"reflect"
	"testing"
)

func TestJourneyBranching(t *testing.T) {
	rows := []journeyEvent{
		{"a", "view"}, {"a", "cart"}, {"a", "buy"},
		{"b", "view"}, {"b", "cart"}, {"b", "cart"},
		{"c", "view"}, {"c", "search"},
		{"d", "view"},
		{"e", "search"}, {"e", "view"},
	}
	for _, tc := range []struct {
		name string
		prefix []string
		want JourneyResult
	}{
		{"root", nil, JourneyResult{Sessions:5, Branches:[]JourneyBranch{{"view",4},{"search",1}}}},
		{"first event", []string{"view"}, JourneyResult{Sessions:4, Ended:1, Branches:[]JourneyBranch{{"cart",2},{"search",1}}}},
		{"next event", []string{"view","cart"}, JourneyResult{Sessions:2, Branches:[]JourneyBranch{{"buy",1},{"cart",1}}}},
		{"not subsequence", []string{"view","buy"}, JourneyResult{Branches:[]JourneyBranch{}}},
		{"terminal", []string{"view","search"}, JourneyResult{Sessions:1, Ended:1, Branches:[]JourneyBranch{}}},
	} {
		t.Run(tc.name,func(t *testing.T){
			if got:=summarizeJourney(rows,tc.prefix,20); !reflect.DeepEqual(got,tc.want) {
				t.Fatalf("got %+v want %+v",got,tc.want)
			}
		})
	}
	got:=summarizeJourney(rows,[]string{"view"},1)
	if got.Sessions!=4 || got.Ended!=1 || got.Other!=1 || !reflect.DeepEqual(got.Branches,[]JourneyBranch{{"cart",2}}) {
		t.Fatalf("branch cap failed: %+v",got)
	}
}
