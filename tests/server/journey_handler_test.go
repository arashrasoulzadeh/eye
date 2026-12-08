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

func TestJourneyHandlerScopeAndPath(t *testing.T) {
	db := newEventsTestDB(t)
	for _, e := range []model.Event{
		{EventID:"02", TenantID:"t1", SessionID:"a", EventName:"cart", ClientTS:10},
		{EventID:"01", TenantID:"t1", SessionID:"a", EventName:"view", ClientTS:10},
		{EventID:"03", TenantID:"t1", SessionID:"b", EventName:"view", ClientTS:11},
		{EventID:"04", TenantID:"t2", SessionID:"a", EventName:"foreign", ClientTS:11},
		{EventID:"05", TenantID:"t1", SessionID:"a", EventName:"outside", ClientTS:100},
		{EventID:"06", TenantID:"t1", SessionID:"b", EventName:"aggregate", ClientTS:12, IsAggregated:true},
	} {
		if err:=db.Create(&e).Error; err!=nil { t.Fatal(err) }
	}
	h:=handler.AdminWorkspaceAuth(db,"fixture-admin",&handler.JourneyHandler{Svc:&service.AnalyticsService{DB:db}})
	base:="/analytics/journeys?tenant_id=t1&from_ts=0&to_ts=50"
	for _, tc:=range []struct{path,key string;status int}{
		{base,"",401},
		{base,"fixture-admin",200},
		{base+"&step=view","fixture-admin",200},
		{"/analytics/journeys?from_ts=0&to_ts=50","fixture-admin",400},
		{base+"&tenant_id=t2","fixture-admin",400},
		{base+"&from_ts=bad","fixture-admin",400},
		{"/analytics/journeys?tenant_id=t1&from_ts=51&to_ts=50","fixture-admin",400},
		{base+"&step=","fixture-admin",400},
	} {
		req:=httptest.NewRequest(http.MethodGet,tc.path,nil)
		req.Header.Set("x-admin-key",tc.key)
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,req)
		if w.Code!=tc.status {t.Fatalf("%s: got %d want %d",tc.path,w.Code,tc.status)}
		if w.Code==200 {
			var got service.JourneyResult
			if err:=json.Unmarshal(w.Body.Bytes(),&got);err!=nil {t.Fatal(err)}
			if got.Sessions!=2 || got.Other!=0 || len(got.Branches)!=1 {t.Fatalf("unexpected result %+v",got)}
			if tc.path==base {
				if got.Ended!=0 || got.Branches[0].EventName!="view" || got.Branches[0].Sessions!=2 {t.Fatalf("unexpected root %+v",got)}
			} else if got.Ended!=1 || got.Branches[0].EventName!="cart" || got.Branches[0].Sessions!=1 {t.Fatalf("unexpected branch %+v",got)}
			if w.Header().Get("Cache-Control")!="no-store" {t.Fatal("missing cache control")}
		}
	}
}
