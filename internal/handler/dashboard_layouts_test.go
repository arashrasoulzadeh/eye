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
