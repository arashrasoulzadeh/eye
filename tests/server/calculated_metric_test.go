package test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestCalculatedMetricHandlerScopeAndCounts(t *testing.T) {
	db := newQueryTestDB(t)
	for _, e := range []model.Event{
		{EventID: "v1", TenantID: "t1", SessionID: "s1", EventName: "view", ClientTS: 10},
		{EventID: "v2", TenantID: "t1", SessionID: "s1", EventName: "view", ClientTS: 11},
		{EventID: "v3", TenantID: "t1", SessionID: "s2", EventName: "view", ClientTS: 12},
		{EventID: "p1", TenantID: "t1", SessionID: "s1", EventName: "purchase", ClientTS: 13},
		{EventID: "p2", TenantID: "t2", SessionID: "s2", EventName: "purchase", ClientTS: 14},
		{EventID: "p3", TenantID: "t1", SessionID: "s2", EventName: "purchase", ClientTS: 99},
		{EventID: "p4", TenantID: "t1", SessionID: "s2", EventName: "purchase", ClientTS: 15, IsAggregated: true},
	} {
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := handler.AdminWorkspaceAuth(db, "fixture-admin", &handler.CalculatedMetricHandler{Svc: &service.AnalyticsService{DB: db}})
	base := "/analytics/calculated-metric?tenant_id=t1&from_ts=0&to_ts=50&left_event=purchase&left_kind=events&right_event=view&right_kind=sessions&operation=percent"
	for _, tc := range []struct {
		path, key string
		status    int
	}{
		{base, "", 401}, {base, "fixture-admin", 200}, {base + "&operation=sum", "fixture-admin", 400}, {base + "&tenant_id=t2", "fixture-admin", 400},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("x-admin-key", tc.key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("status=%d want %d", w.Code, tc.status)
		}
		if w.Code == 200 {
			var result service.CalculatedMetricResult
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Left != 1 || result.Right != 2 || result.Value == nil || *result.Value != 50 {
				t.Fatalf("unexpected metric %+v", result)
			}
		}
	}
}

func TestCalculatedMetricIdentifiedUsers(t *testing.T) {
	db := newQueryTestDB(t)
	for _, event := range []model.Event{
		{EventID: "a", TenantID: "t1", UserID: "u1", EventName: "view", ClientTS: 10},
		{EventID: "b", TenantID: "t1", UserID: "u1", EventName: "view", ClientTS: 11},
		{EventID: "c", TenantID: "t1", UserID: "u2", EventName: "view", ClientTS: 12},
		{EventID: "d", TenantID: "t1", EventName: "view", ClientTS: 13},
		{EventID: "e", TenantID: "t2", UserID: "u3", EventName: "view", ClientTS: 14},
		{EventID: "f", TenantID: "t1", UserID: "u4", EventName: "view", ClientTS: 15, IsAggregated: true},
	} {
		if err := db.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &service.AnalyticsService{DB: db}
	got, err := svc.CalculatedMetric(context.Background(), "t1", 0, 20,
		service.MetricOperand{Event: "view", Kind: "users"}, service.MetricOperand{Event: "view", Kind: "events"}, "percent")
	if err != nil || got.Left != 2 || got.Right != 4 || got.Value == nil || *got.Value != 50 {
		t.Fatalf("%+v %v", got, err)
	}
}
