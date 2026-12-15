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

func TestNaturalAnalyticsCountsDistinctStoredUserIDs(t *testing.T) {
	db := newQueryTestDB(t)
	for _, e := range []model.Event{
		{EventID:"u1",TenantID:"t1",SessionID:"s1",UserID:"alice",EventName:"view",ClientTS:10},
		{EventID:"u2",TenantID:"t1",SessionID:"s2",UserID:"alice",EventName:"view",ClientTS:11},
		{EventID:"u3",TenantID:"t1",SessionID:"s3",UserID:"bob",EventName:"view",ClientTS:20},
		{EventID:"u4",TenantID:"t1",SessionID:"s4",UserID:"",EventName:"view",ClientTS:12},
		{EventID:"u5",TenantID:"t2",SessionID:"s5",UserID:"other-tenant",EventName:"view",ClientTS:12},
		{EventID:"u6",TenantID:"t1",SessionID:"s6",UserID:"outside",EventName:"view",ClientTS:21},
		{EventID:"u7",TenantID:"t1",SessionID:"s7",UserID:"aggregate",EventName:"view",ClientTS:12,IsAggregated:true},
		{EventID:"u8",TenantID:"t1",SessionID:"s8",UserID:"other-event",EventName:"click",ClientTS:12},
		{EventID:"u9",TenantID:"t1",SessionID:"s9",UserID:"before",EventName:"view",ClientTS:9},
	} { if err:=db.Create(&e).Error;err!=nil {t.Fatal(err)} }
	h := handler.AdminWorkspaceAuth(db,"fixture-admin",&handler.NaturalAnalyticsHandler{Svc:&service.AnalyticsService{DB:db}})
	for _, fixture := range []struct{question,key string; code int; count int64}{
		{`How many identified users had "view"?`,"fixture-admin",200,2},
		{`چند کاربر دارای شناسه رویداد "view" داشتند؟`,"fixture-admin",200,2},
		{`How many identified users had "missing"?`,"fixture-admin",200,0},
		{`How many identified users had "view' OR 1=1 --"?`,"fixture-admin",200,0},
		{`How many identified users had "view"?`,"",401,0},
		{`How many users had "view"?`,"fixture-admin",400,0},
	} {
		body,err:=json.Marshal(service.NaturalAnalyticsRequest{TenantID:"t1",FromTS:10,ToTS:20,Question:fixture.question})
		if err!=nil {t.Fatal(err)}
		req:=httptest.NewRequest(http.MethodPost,"/analytics/ask",strings.NewReader(string(body)))
		req.Header.Set("x-admin-key",fixture.key)
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,req)
		if w.Code!=fixture.code {t.Fatalf("%q: code=%d body=%s",fixture.question,w.Code,w.Body.String())}
		if w.Code!=200 {continue}
		var result service.NaturalAnalyticsResult
		if err:=json.Unmarshal(w.Body.Bytes(),&result);err!=nil || result.Kind!="users" || result.Count!=fixture.count || result.TenantID!="t1" || result.FromTS!=10 || result.ToTS!=20 {
			t.Fatalf("%q: result=%+v err=%v",fixture.question,result,err)
		}
	}
}
