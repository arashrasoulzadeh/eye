package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestDashboardLayoutsPersistAndRejectStaleOrInvalidEdits(t *testing.T) {
	db := newAnalyticsTestDB(t)
	if err := db.AutoMigrate(&model.DashboardLayouts{}); err != nil {
		t.Fatal(err)
	}
	h := &handler.DashboardLayoutsHandler{DB: db}
	call := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/admin/dashboard-layouts", strings.NewReader(body)))
		return w
	}
	initial := call(http.MethodGet, "")
	if initial.Code != 200 {
		t.Fatal(initial.Body.String())
	}
	var state struct {
		Revision   int               `json:"revision"`
		Dashboards []json.RawMessage `json:"dashboards"`
	}
	if err := json.Unmarshal(initial.Body.Bytes(), &state); err != nil || len(state.Dashboards) != 0 {
		t.Fatal(initial.Body.String())
	}
	body := `{"revision":0,"dashboards":[{"id":"overview","name":"Overview","widgets":[{"id":"w1","type":"events","size":"small"}]}]}`
	if w := call(http.MethodPut, body); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if w := call(http.MethodPut, body); w.Code != 409 {
		t.Fatalf("stale: %d", w.Code)
	}
	invalid := `{"revision":1,"dashboards":[{"id":"x","name":"X","widgets":[{"id":"w","type":"unknown","size":"small"}]}]}`
	if w := call(http.MethodPut, invalid); w.Code != 400 {
		t.Fatalf("invalid: %d", w.Code)
	}
	if w := call(http.MethodGet, ""); !strings.Contains(w.Body.String(), "Overview") {
		t.Fatal(w.Body.String())
	}
}

func TestDashboardCacheExposesGlobalMetricsAndSummary(t *testing.T) {
	db := newAnalyticsTestDB(t)
	if err := db.AutoMigrate(&model.DashboardCache{}, &model.Event{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DashboardCache{ID: 1, OnlineUsers: 7, RetentionRate: 0.25, EventsByHour: "[]", EventsByTenant: "[]"}).Error; err != nil {
		t.Fatal(err)
	}
	h := &handler.DashboardCacheHandler{Svc: &service.DashboardCacheService{DB: db}}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/dashboard-cache?from_ts=100&to_ts=200&summary=true", nil))
	var body struct {
		Users     int64             `json:"users"`
		Online    int64             `json:"online_users"`
		Retention float64           `json:"retention_rate"`
		Hours     []json.RawMessage `json:"events_by_hour"`
	}
	if w.Code != 200 {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Online != 7 || body.Retention != 0.25 || body.Hours == nil || len(body.Hours) != 0 {
		t.Fatalf("unexpected response: %s", w.Body.String())
	}
}
