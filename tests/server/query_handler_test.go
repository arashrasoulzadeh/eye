package test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func newQueryTestDB(t *testing.T) *gorm.DB {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	r := repository.New(db)
	if err := r.Migrate(); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestQueryHandlerFiltersByEventName(t *testing.T) {
	db := newQueryTestDB(t)
	db.Create(&model.Event{EventID: "e1", SessionID: "s1", TenantID: "t1", EventName: "click"})
	db.Create(&model.Event{EventID: "e2", SessionID: "s1", TenantID: "t1", EventName: "view"})
	db.Create(&model.Event{EventID: "e3", SessionID: "s1", TenantID: "t1", EventName: "click"})

	h := &handler.QueryHandler{Svc: &service.QueryService{DB: db}}
	req := httptest.NewRequest(http.MethodGet, "/query?event_name=click", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var list []model.Event
	if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 click events, got %d", len(list))
	}
	for _, e := range list {
		if e.EventName != "click" {
			t.Errorf("unexpected event in results: %+v", e)
		}
	}
}

func TestQueryHandlerSortDescReturnsNewestFirst(t *testing.T) {
	db := newQueryTestDB(t)
	db.Create(&model.Event{EventID: "e1", SessionID: "s1", TenantID: "t1", EventName: "click", ClientTS: 100})
	db.Create(&model.Event{EventID: "e2", SessionID: "s1", TenantID: "t1", EventName: "click", ClientTS: 300})
	db.Create(&model.Event{EventID: "e3", SessionID: "s1", TenantID: "t1", EventName: "click", ClientTS: 200})

	h := &handler.QueryHandler{Svc: &service.QueryService{DB: db}}
	req := httptest.NewRequest(http.MethodGet, "/query?tenant_id=t1&sort=desc", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var list []model.Event
	if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].EventID != "e2" || list[1].EventID != "e3" || list[2].EventID != "e1" {
		t.Fatalf("expected newest-first order [e2 e3 e1], got %+v", list)
	}
}

func TestQueryHandlerNoMatchesReturnsEmptyList(t *testing.T) {
	db := newQueryTestDB(t)
	h := &handler.QueryHandler{Svc: &service.QueryService{DB: db}}
	req := httptest.NewRequest(http.MethodGet, "/query?event_name=nope", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var list []model.Event
	if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("expected no results, got %d", len(list))
	}
}

func TestQueryHandlerFiltersByTenantSessionAndTimeRangeWithPagination(t *testing.T) {
	db := newQueryTestDB(t)
	db.Create(&model.Event{EventID: "e1", SessionID: "s1", TenantID: "t1", EventName: "click", ClientTS: 100})
	db.Create(&model.Event{EventID: "e2", SessionID: "s1", TenantID: "t1", EventName: "click", ClientTS: 200})
	db.Create(&model.Event{EventID: "e3", SessionID: "s2", TenantID: "t1", EventName: "click", ClientTS: 150})
	db.Create(&model.Event{EventID: "e4", SessionID: "s1", TenantID: "t2", EventName: "click", ClientTS: 150})

	h := &handler.QueryHandler{Svc: &service.QueryService{DB: db}}

	req := httptest.NewRequest(http.MethodGet, "/query?tenant_id=t1&session_id=s1", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var list []model.Event
	if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("tenant_id=t1&session_id=s1: expected 2, got %d", len(list))
	}

	req2 := httptest.NewRequest(http.MethodGet, "/query?tenant_id=t1&from_ts=120&to_ts=160", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)
	var list2 []model.Event
	if err := json.NewDecoder(w2.Body).Decode(&list2); err != nil {
		t.Fatal(err)
	}
	if len(list2) != 1 || list2[0].EventID != "e3" {
		t.Fatalf("time range filter: expected exactly e3, got %+v", list2)
	}

	req3 := httptest.NewRequest(http.MethodGet, "/query?tenant_id=t1&limit=1&offset=1", nil)
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, req3)
	var list3 []model.Event
	if err := json.NewDecoder(w3.Body).Decode(&list3); err != nil {
		t.Fatal(err)
	}
	if len(list3) != 1 {
		t.Fatalf("pagination: expected 1, got %d", len(list3))
	}
}


func TestFreshSessionQueryBypassesCachedHistoryAfterErasure(t *testing.T) {
	db := newQueryTestDB(t)
	if err := db.Create(&model.Event{EventID:"gone", TenantID:"t1", SessionID:"s1", ClientTS:100}).Error; err != nil { t.Fatal(err) }
	if err := db.Create(&model.Event{EventID:"other", TenantID:"t2", SessionID:"s1", ClientTS:100}).Error; err != nil { t.Fatal(err) }
	h := &handler.QueryHandler{Svc:&service.QueryService{DB:db}}
	read := func(suffix string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/query"+suffix, nil))
		return w
	}
	scope := "?tenant_id=t1&session_id=s1"
	before := read(scope)
	var original []model.Event
	if err := json.Unmarshal(before.Body.Bytes(), &original); err != nil || len(original) != 1 || original[0].EventID != "gone" { t.Fatalf("warm cache: %s (%v)", before.Body.String(), err) }
	if err := db.Where("event_id = ?", "gone").Delete(&model.Event{}).Error; err != nil { t.Fatal(err) }
	if err := db.Create(&model.Event{EventID:"new", TenantID:"t1", SessionID:"s1", ClientTS:200}).Error; err != nil { t.Fatal(err) }
	w := read(scope+"&fresh=true&page=true")
	var page struct { Items []model.Event; Total int64 }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].EventID != "new" { t.Fatalf("fresh history: %d %s", w.Code,w.Body.String()) }
	if w := read("?tenant_id=t1&fresh=true"); w.Code != http.StatusBadRequest { t.Fatalf("unscoped fresh read status: %d",w.Code) }
	if w := read(scope+"&fresh=true&limit=501"); w.Code != http.StatusBadRequest { t.Fatalf("unbounded fresh read status: %d",w.Code) }
}

func TestQueryHandlerRejectsInvalidOrUnboundedParametersBeforeRead(t *testing.T) {
	h:=&handler.QueryHandler{} // invalid input must never reach the database
	for _,query:=range []string{"limit=1001","limit=-1","limit=0","limit=invalid","limit=999999999999999999999999","offset=-1","offset=invalid","from_ts=bad","to_ts=bad","from_ts=2&to_ts=1","limit=1&limit=2"}{
		t.Run(query,func(t *testing.T){
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/query?"+query,nil))
			if w.Code!=http.StatusBadRequest{t.Fatalf("status=%d",w.Code)}
		})
	}
}

func TestQueryHandlerAcceptsMaximumPage(t *testing.T) {
	db:=newQueryTestDB(t)
	h:=&handler.QueryHandler{Svc:&service.QueryService{DB:db}}
	w:=httptest.NewRecorder()
	h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/query?limit=1000&offset=0&page=true",nil))
	var page struct{Limit int}
	if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&page)!=nil||page.Limit!=1000{t.Fatalf("status=%d body=%s",w.Code,w.Body.String())}
}

func TestQueryHandlerDoesNotExposeDatabaseDiagnostics(t *testing.T) {
	const private = "fixture-private-database-diagnostic"
	for _, tc := range []struct {
		name string
		failAt int
		suffix string
	}{
		{"filter", 1, ""},
		{"count", 2, "&page=true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newQueryTestDB(t)
			calls := 0
			h := &handler.QueryHandler{Svc: &service.QueryService{
				DB: db,
				SetTenantContext: func(_ *gorm.DB, tenant string) error {
					if tenant != "t1" {
						t.Fatalf("unexpected tenant scope: %s", tenant)
					}
					calls++
					if calls == tc.failAt {
						return errors.New(private)
					}
					return nil
				},
			}}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet,
				"/query?tenant_id=t1&session_id=s1&fresh=true"+tc.suffix, nil))
			if w.Code != http.StatusInternalServerError || calls != tc.failAt {
				t.Fatalf("status=%d scope calls=%d", w.Code, calls)
			}
			if strings.Contains(w.Body.String(), private) || strings.TrimSpace(w.Body.String()) != "event query unavailable" {
				t.Fatalf("unexpected public error: %q", w.Body.String())
			}
		})
	}
}

func TestQueryHandlerRejectsAmbiguousModesAndPreventsCaching(t *testing.T) {
	invalid := &handler.QueryHandler{} // reject before accessing the service
	for _, query := range []string{
		"fresh=true&fresh=false", "page=false&page=true",
		"fresh=TRUE", "page=1", "fresh=", "page=",
		"fresh=typo", "page=typo",
	} {
		t.Run(query, func(t *testing.T) {
			w := httptest.NewRecorder()
			invalid.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/query?"+query, nil))
			if w.Code != http.StatusBadRequest || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d cache=%q", w.Code, w.Header().Get("Cache-Control"))
			}
		})
	}
	db := newQueryTestDB(t)
	if err := db.Create(&model.Event{EventID:"fixture", TenantID:"t1", SessionID:"s1"}).Error; err != nil {
		t.Fatal(err)
	}
	h := &handler.QueryHandler{Svc:&service.QueryService{DB:db}}
	for _, tc := range []struct{ query string; page bool }{
		{"", false}, {"&fresh=false&page=false", false},
		{"&fresh=true&page=false", false}, {"&fresh=false&page=true", true},
		{"&fresh=true&page=true", true},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/query?tenant_id=t1&session_id=s1"+tc.query, nil))
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("mode %q: status=%d cache=%q", tc.query, w.Code, w.Header().Get("Cache-Control"))
		}
		var rows []model.Event
		if tc.page {
			var page struct { Items []model.Event; Total int64 }
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Total != 1 {
				t.Fatalf("invalid page for %q: %v", tc.query, err)
			}
			rows = page.Items
		} else if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].EventID != "fixture" {
			t.Fatalf("unexpected rows for %q", tc.query)
		}
	}
}
