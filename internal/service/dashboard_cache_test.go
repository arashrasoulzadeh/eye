package service

import (
	"encoding/json"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

func TestDashboardHourBreakdownRespectsRange(t *testing.T) {
	from := time.Date(2026, 11, 13, 10, 37, 0, 0, time.UTC).UnixMilli()
	to := time.Date(2026, 11, 13, 10, 41, 0, 0, time.UTC).UnixMilli()
	events := []model.Event{{ClientTS: time.Date(2026, 11, 13, 10, 39, 0, 0, time.UTC).UnixMilli()}}

	var points []struct {
		Label string `json:"label"`
		Value int64  `json:"value"`
	}
	if err := json.Unmarshal([]byte(dashboardHourBreakdown(events, from, to)), &points); err != nil {
		t.Fatalf("decode chart points: %v", err)
	}
	if len(points) != 1 || points[0].Value != 1 {
		t.Fatalf("unexpected range chart: %#v", points)
	}
}

func TestDashboardHourBreakdownUsesRollingTwentyFourHours(t *testing.T) {
	from := time.Date(2026, 11, 12, 13, 0, 0, 0, time.UTC).UnixMilli()
	to := time.Date(2026, 11, 13, 13, 0, 0, 0, time.UTC).UnixMilli()
	events := []model.Event{{ClientTS: from}, {ClientTS: to}}
	var points []struct {
		Label string `json:"label"`
		Value int64  `json:"value"`
	}
	if err := json.Unmarshal([]byte(dashboardHourBreakdown(events, from, to)), &points); err != nil {
		t.Fatalf("decode chart points: %v", err)
	}
	if len(points) != 25 || points[0].Label != time.UnixMilli(from).In(time.Local).Format("Jan 2 15:00") || points[24].Label != time.UnixMilli(to).In(time.Local).Format("Jan 2 15:00") {
		t.Fatalf("unexpected rolling range: first=%q last=%q points=%d", points[0].Label, points[len(points)-1].Label, len(points))
	}
}

func newTestDB_dashboard_cache_test(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&model.Tenant{}, &model.Session{}, &model.Event{}, &model.DashboardCache{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestDashboardCacheService_Refresh(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	svc := &DashboardCacheService{DB: db}

	// Setup test data
	db.Create(&model.Tenant{ID: "t1", Name: "Test Tenant"})
	db.Create(&model.Session{ID: "s1", TenantID: "t1"})
	db.Create(&model.Event{EventID: "e1", SessionID: "s1", TenantID: "t1", EventName: "click", ClientTS: time.Now().UnixMilli()})

	if err := svc.Refresh(); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	cache, err := svc.Get()
	if err != nil {
		t.Fatalf("get: %v", err)
	}

	if cache.Events != 1 {
		t.Errorf("Events = %d, want 1", cache.Events)
	}
	if cache.Sessions != 1 {
		t.Errorf("Sessions = %d, want 1", cache.Sessions)
	}
	if cache.Tenants != 1 {
		t.Errorf("Tenants = %d, want 1", cache.Tenants)
	}
	if cache.EventsByHour == "" {
		t.Error("EventsByHour should not be empty")
	}
	if cache.EventsByTenant == "" {
		t.Error("EventsByTenant should not be empty")
	}
}

func TestDashboardCacheService_GetNotFound(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	svc := &DashboardCacheService{DB: db}

	_, err := svc.Get()
	if err == nil {
		t.Error("expected error for missing cache")
	}
}

func TestDashboardCacheService_GetRangeDoesNotTruncateChartInput(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	svc := &DashboardCacheService{DB: db}
	from := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC).UnixMilli()
	to := time.Date(2026, 11, 13, 11, 0, 0, 0, time.UTC).UnixMilli()
	db.Create(&model.DashboardCache{ID: 1})
	for i := 0; i < 1001; i++ {
		db.Create(&model.Event{EventID: string(rune(i + 1)), TenantID: "t1", EventName: "click", ClientTS: from + int64(i)})
	}

	cache, err := svc.GetRange(from, to)
	if err != nil {
		t.Fatalf("get range: %v", err)
	}
	var points []struct {
		Value int64 `json:"value"`
	}
	if err := json.Unmarshal([]byte(cache.EventsByHour), &points); err != nil {
		t.Fatalf("decode chart points: %v", err)
	}
	if len(points) != 2 || points[0].Value != 1001 {
		t.Fatalf("chart dropped events: %#v", points)
	}
}

func TestDashboardRangeAggregatesWithinTenantAndPreservesGlobalMetrics(t *testing.T) {
	db := newTestDB_dashboard_cache_test(t)
	from := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC).UnixMilli()
	to := from + int64(time.Hour/time.Millisecond)
	db.Create(&model.DashboardCache{ID: 1, OnlineUsers: 7, RetentionRate: 0.25, UpdatedAt: from})
	db.Create(&model.Tenant{ID: "a", Name: "Alpha"})
	db.Create(&model.Tenant{ID: "b", Name: "Beta"})
	for _, event := range []model.Event{
		{EventID: "1", TenantID: "a", SessionID: "s1", ClientTS: from + 1},
		{EventID: "2", TenantID: "a", SessionID: "s1", ClientTS: from + 2},
		{EventID: "3", TenantID: "a", SessionID: "s2", ClientTS: from + 3, IsAggregated: true},
		{EventID: "4", TenantID: "b", SessionID: "s3", ClientTS: from + 4},
		{EventID: "5", TenantID: "a", SessionID: "s4", ClientTS: to + 1},
	} {
		if err := db.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
	}
	cache, err := (&DashboardCacheService{DB: db}).GetTenantRange("a", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if cache.Events != 2 || cache.Sessions != 1 || cache.Users != 1 || cache.OnlineUsers != 7 || cache.RetentionRate != 0.25 || cache.UpdatedAt != from {
		t.Fatalf("unexpected scoped cache: %+v", cache)
	}
	var tenants []struct {
		Label string
		Value int64
	}
	if err := json.Unmarshal([]byte(cache.EventsByTenant), &tenants); err != nil {
		t.Fatal(err)
	}
	if len(tenants) != 1 || tenants[0].Label != "Alpha" || tenants[0].Value != 2 {
		t.Fatalf("unexpected tenants: %+v", tenants)
	}
}
