package test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestNaturalAnalyticsScopeAndGrammar(t *testing.T) {
	db := newQueryTestDB(t)
	for _, e := range []model.Event{
		{EventID: "v1", TenantID: "t1", SessionID: "s1", EventName: "view", ClientTS: 10},
		{EventID: "v2", TenantID: "t1", SessionID: "s1", EventName: "view", ClientTS: 11},
		{EventID: "v3", TenantID: "t1", SessionID: "s2", EventName: "view", ClientTS: 12},
		{EventID: "v4", TenantID: "t2", SessionID: "s3", EventName: "view", ClientTS: 13},
		{EventID: "v5", TenantID: "t1", SessionID: "s4", EventName: "view", ClientTS: 99},
		{EventID: "v6", TenantID: "t1", SessionID: "s5", EventName: "view", ClientTS: 14, IsAggregated: true},
	} {
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := handler.AdminWorkspaceAuth(db, "fixture-admin", &handler.NaturalAnalyticsHandler{Svc: &service.AnalyticsService{DB: db}})
	call := func(method, key, question, tenant string, from, to int64, extra string) *httptest.ResponseRecorder {
		data, err := json.Marshal(map[string]any{"tenant_id": tenant, "from_ts": from, "to_ts": to, "question": question})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/analytics/ask", strings.NewReader(string(data)+extra))
		req.Header.Set("x-admin-key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, tc := range []struct {
		q, kind string
		count   int64
	}{
		{`How many events were recorded?`, "events", 3},
		{`How many sessions were active?`, "sessions", 2},
		{`How many identified users were active?`, "users", 0},
		{`چند رویداد ثبت شد؟`, "events", 3},
		{`How many events named "view"?`, "events", 3},
		{`How many sessions had "view"?`, "sessions", 2},
		{`چند رویداد با نام "view"؟`, "events", 3},
		{`چند نشست دارای "view" بود؟`, "sessions", 2},
		{`How many events named "view' OR 1=1 --"?`, "events", 0},
	} {
		w := call(http.MethodPost, "fixture-admin", tc.q, "t1", 0, 50, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", tc.q, w.Code, w.Body.String())
		}
		var got service.NaturalAnalyticsResult
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Kind != tc.kind || got.Count != tc.count || got.TenantID != "t1" || got.FromTS != 0 || got.ToTS != 50 {
			t.Fatalf("unexpected result %+v %v", got, err)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing cache control")
		}
	}
	for _, tc := range []struct {
		method, key, q, tenant, extra string
		from, to                      int64
		code                          int
	}{
		{"POST", "", `How many events named "view"?`, "t1", "", 0, 50, 401},
		{"GET", "fixture-admin", `How many events named "view"?`, "t1", "", 0, 50, 405},
		{"POST", "fixture-admin", "select * from events", "t1", "", 0, 50, 400},
		{"POST", "fixture-admin", `How many events named "view"?`, "", "", 0, 50, 400},
		{"POST", "fixture-admin", `How many events named "view"?`, "t1", "", 0, 32 * 86400000, 400},
		{"POST", "fixture-admin", `How many events named "view"?`, "t1", " {}", 0, 50, 400},
		{"POST", "fixture-admin", `How many events named "view"?`, "t1", strings.Repeat(" ", 8192), 0, 50, 413},
	} {
		if w := call(tc.method, tc.key, tc.q, tc.tenant, tc.from, tc.to, tc.extra); w.Code != tc.code {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}

func TestNaturalAnalyticsEventsPerSession(t *testing.T) {
	db := newQueryTestDB(t)
	for _, event := range []model.Event{
		{EventID: "avg1", TenantID: "t1", SessionID: "s1", EventName: "view", ClientTS: 10},
		{EventID: "avg2", TenantID: "t1", SessionID: "s1", EventName: "click", ClientTS: 11},
		{EventID: "avg3", TenantID: "t1", SessionID: "s2", EventName: "view", ClientTS: 12},
		{EventID: "avg4", TenantID: "t1", SessionID: "", EventName: "view", ClientTS: 13},
		{EventID: "avg5", TenantID: "t2", SessionID: "s3", EventName: "view", ClientTS: 12},
		{EventID: "avg6", TenantID: "t1", SessionID: "s4", EventName: "view", ClientTS: 12, IsAggregated: true},
	} {
		if err := db.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &service.AnalyticsService{DB: db}
	for _, question := range []string{"What was the average number of events per session?", "میانگین تعداد رویداد در هر نشست چقدر بود؟"} {
		got, err := svc.AskNaturalAnalytics(context.Background(), service.NaturalAnalyticsRequest{TenantID: "t1", FromTS: 0, ToTS: 20, Question: question})
		if err != nil || got.Kind != "events_per_session" || got.Count != 3 || got.Sessions == nil || *got.Sessions != 2 {
			t.Fatalf("%q: %+v %v", question, got, err)
		}
	}
	empty, err := svc.AskNaturalAnalytics(context.Background(), service.NaturalAnalyticsRequest{TenantID: "empty", FromTS: 0, ToTS: 20, Question: "What was the average number of events per session?"})
	if err != nil || empty.Count != 0 || empty.Sessions == nil || *empty.Sessions != 0 {
		t.Fatalf("empty: %+v %v", empty, err)
	}
}
