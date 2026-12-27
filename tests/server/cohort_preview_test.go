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

func TestAdvancedCohortPreview(t *testing.T) {
	db := newCohortTestDB(t)
	for _, e := range []model.Event{
		{EventID:"1",TenantID:"t1",SessionID:"a",EventName:"view",ClientTS:10},
		{EventID:"2",TenantID:"t1",SessionID:"a",EventName:"view",ClientTS:11},
		{EventID:"3",TenantID:"t1",SessionID:"a",EventName:"buy",ClientTS:12},
		{EventID:"4",TenantID:"t1",SessionID:"b",EventName:"buy",ClientTS:12},
		{EventID:"5",TenantID:"t1",SessionID:"b",EventName:"view",ClientTS:13},
		{EventID:"6",TenantID:"t2",SessionID:"b",EventName:"view",ClientTS:14},
		{EventID:"7",TenantID:"t1",SessionID:"b",EventName:"view",ClientTS:100},
		{EventID:"8",TenantID:"t1",SessionID:"b",EventName:"view",ClientTS:15,IsAggregated:true},
		{EventID:"9",TenantID:"t1",SessionID:"",EventName:"buy",ClientTS:15},
		{EventID:"10",TenantID:"t1",SessionID:"c",EventName:"view",ClientTS:16},
		{EventID:"11",TenantID:"t1",SessionID:"c",EventName:"view",ClientTS:17},
	} { if err:=db.Create(&e).Error;err!=nil {t.Fatal(err)} }
	h:=handler.AdminWorkspaceAuth(db,"fixture-admin",&handler.CohortPreviewHandler{Svc:&service.QueryService{DB:db}})
	base:="/cohorts/preview?tenant_id=t1&from_ts=0&to_ts=50&event=view&min_count=2&event=buy&min_count=1"
	for _,tc:=range []struct{path,key string;status int;count int}{
		{base+"&mode=all","",401,0},
		{base+"&mode=all","fixture-admin",200,1},
		{base+"&mode=all&max_count=2&max_count=1","fixture-admin",200,1},
		{base+"&mode=all&max_count=1&max_count=1","fixture-admin",400,0},
		{base+"&mode=all&max_count=2","fixture-admin",400,0},
		{base+"&mode=any","fixture-admin",200,3},
		{base+"&mode=unknown","fixture-admin",400,0},
		{base+"&mode=all&tenant_id=t2","fixture-admin",400,0},
		{base+"&mode=all&event=view&min_count=1","fixture-admin",400,0},
		{base+"&mode=all&event=other","fixture-admin",400,0},
		{"/cohorts/preview?tenant_id=t1&from_ts=0&to_ts=9999999999&mode=all&event=view&min_count=1","fixture-admin",400,0},
	} {
		req:=httptest.NewRequest(http.MethodGet,tc.path,nil);req.Header.Set("x-admin-key",tc.key)
		w:=httptest.NewRecorder();h.ServeHTTP(w,req)
		if w.Code!=tc.status {t.Fatalf("%s: status=%d want %d",tc.path,w.Code,tc.status)}
		if w.Code==200 {
			var result struct {Sessions int}
			if err:=json.Unmarshal(w.Body.Bytes(),&result);err!=nil||result.Sessions!=tc.count {t.Fatalf("unexpected result %+v",result)}
			if w.Header().Get("Cache-Control")!="no-store" {t.Fatal("missing cache control")}
		}
	}
	var saved int64
	if err:=db.Model(&model.Cohort{}).Count(&saved).Error;err!=nil||saved!=0 {t.Fatal("preview modified cohorts")}
}
