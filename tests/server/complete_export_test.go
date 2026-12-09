package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestCompleteEventExportFailsClosed(t *testing.T) {
	db:=newQueryTestDB(t)
	for _,e:=range []model.Event{
		{EventID:"e1",TenantID:"t1",SessionID:"s1",ClientTS:10,EventName:"click"},
		{EventID:"e2",TenantID:"t1",SessionID:"s1",ClientTS:11,EventName:"click"},
		{EventID:"foreign",TenantID:"t2",SessionID:"s1",ClientTS:12,EventName:"click"},
		{EventID:"outside",TenantID:"t1",SessionID:"s1",ClientTS:100,EventName:"click"},
	} {if err:=db.Create(&e).Error;err!=nil {t.Fatal(err)}}
	h:=handler.AdminWorkspaceAuth(db,"fixture-admin",&handler.ExportHandler{Svc:&service.QueryService{DB:db}})
	base:="/export/events?tenant_id=t1&format=json&complete=true&from_ts=0&to_ts=50"
	for _,tc:=range []struct{path,key string;status int}{
		{base+"&limit=2","",401},
		{base+"&limit=2","fixture-admin",200},
		{base+"&limit=1","fixture-admin",422},
		{base+"&limit=0","fixture-admin",400},
		{base+"&limit=1001","fixture-admin",400},
		{base+"&tenant_id=t2","fixture-admin",400},
		{base+"&from_ts=bad","fixture-admin",400},
		{"/export/events?tenant_id=t1&complete=true&limit=2&from_ts=bad&to_ts=50","fixture-admin",400},
		{"/export/events?tenant_id=t1&complete=true&limit=2","fixture-admin",400},
		{"/export/events?tenant_id=t1&complete=true&limit=2&from_ts=51&to_ts=50","fixture-admin",400},
	} {
		req:=httptest.NewRequest(http.MethodGet,tc.path,nil);req.Header.Set("x-admin-key",tc.key)
		w:=httptest.NewRecorder();h.ServeHTTP(w,req)
		if w.Code!=tc.status{t.Fatalf("%s: status=%d want %d",tc.path,w.Code,tc.status)}
		if w.Code==200 {
			var rows []model.Event
			if err:=json.Unmarshal(w.Body.Bytes(),&rows);err!=nil || len(rows)!=2 || rows[0].EventID!="e1" || rows[1].EventID!="e2" {t.Fatal("incorrect complete scoped export")}
			if w.Header().Get("Cache-Control")!="no-store" || w.Header().Get("X-Eye-Export-Complete")!="true"{t.Fatal("missing complete export contract")}
		}
	}
}

func TestEventExportRejectsMalformedFilters(t *testing.T) {
	db := newQueryTestDB(t)
	for _, e := range []model.Event{
		{EventID: "inside", TenantID: "t1", ClientTS: 10, EventName: "click"},
		{EventID: "outside", TenantID: "t1", ClientTS: 100, EventName: "click"},
		{EventID: "foreign", TenantID: "t2", ClientTS: 10, EventName: "click"},
	} {
		if err := db.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := &handler.ExportHandler{Svc: &service.QueryService{DB: db}}
	for _, query := range []string{
		"tenant_id=t1&complete=%zz",
		"tenant_id=t1&from_ts=%zz",
		"tenant_id=t1&event_name=click%zz",
		"tenant_id=t1&tenant_id=t2",
		"tenant_id=t1&from_ts=bad",
		"tenant_id=t1&to_ts=bad",
		"tenant_id=t1&from_ts=0&from_ts=90",
		"tenant_id=t1&to_ts=50&to_ts=100",
		"tenant_id=t1&event_name=click&event_name=other",
		"tenant_id=t1&session_id=s1&session_id=s2",
		"tenant_id=t1&format=json&format=csv",
		"tenant_id=t1&from_ts=51&to_ts=50",
	} {
		t.Run(query, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/export/events?"+query, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("malformed export returned %d, want 400", w.Code)
			}
			if w.Header().Get("Content-Disposition") != "" {
				t.Fatal("invalid request must not produce an export")
			}
		})
	}
	for _, query := range []string{
		"tenant_id=t1&from_ts=0&to_ts=50",
		"tenant_id=t1&from_ts=&to_ts=50",
	} {
		req := httptest.NewRequest(http.MethodGet, "/export/events?"+query, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var rows []model.Event
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &rows) != nil ||
			len(rows) != 1 || rows[0].EventID != "inside" {
			t.Fatal("valid legacy export must retain its scope")
		}
	}
}
