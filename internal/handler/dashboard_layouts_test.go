package handler

import "testing"

func TestCustomDashboardWidgetValidation(t *testing.T) {
	valid := dashboardDocument{Dashboards: []dashboardLayout{{ID: "board", Name: "Board", Widgets: []dashboardWidget{{
		ID: "custom", Type: "custom", Size: "wide", Config: &dashboardWidgetConfig{Visualization: "table", SQL: "SELECT type, COUNT(*) AS total FROM events GROUP BY type", X: 0, Y: 1},
	}}}}}
	if !validDashboardDocument(valid) {
		t.Fatal("valid custom widget rejected")
	}
	for _, config := range []*dashboardWidgetConfig{nil, {Visualization: "unknown", SQL: "SELECT 1"}, {Visualization: "table", SQL: "DELETE FROM events"}, {Visualization: "line", SQL: "SELECT * FROM events", X: -1}} {
		valid.Dashboards[0].Widgets[0].Config = config
		if validDashboardDocument(valid) {
			t.Fatalf("invalid config accepted: %#v", config)
		}
	}
}

func TestDashboardGridValidation(t *testing.T) {
	doc := dashboardDocument{Dashboards: []dashboardLayout{{ID: "board", Name: "Board", Widgets: []dashboardWidget{{ID: "a", Type: "events", Size: "small", Columns: 4, GridX: 8, GridY: 0, Rows: 2}}}}}
	if !validDashboardDocument(doc) {
		t.Fatal("valid grid position rejected")
	}
	doc.Dashboards[0].Widgets[0].GridX = 9
	if validDashboardDocument(doc) {
		t.Fatal("out-of-grid widget accepted")
	}
}

func TestDashboardWidgetFixedTimeRange(t *testing.T) {
	config := &dashboardWidgetConfig{Visualization: "metric", SQL: "SELECT COUNT(*) FROM events", TimeRange: &dashboardTimeRange{From: 100, To: 200}}
	doc := dashboardDocument{Dashboards: []dashboardLayout{{ID: "board", Name: "Board", Widgets: []dashboardWidget{{ID: "a", Type: "custom", Size: "small", Config: config}}}}}
	if !validDashboardDocument(doc) {
		t.Fatal("valid fixed time range rejected")
	}
	config.TimeRange.To = 99
	if validDashboardDocument(doc) {
		t.Fatal("reversed fixed time range accepted")
	}
}
