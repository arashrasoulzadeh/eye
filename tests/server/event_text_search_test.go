package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestEventTextSearchScopeLiteralAndPagination(t *testing.T) {
	db := newQueryTestDB(t)
	for _, e := range []model.Event{
		{EventID:"name",TenantID:"t1",SessionID:"s1",ClientTS:10,EventName:"Offer 50%_OFF!"},
		{EventID:"payload",TenantID:"t1",SessionID:"s1",ClientTS:11,EventName:"click",Payload:`{"message":"50%_off!"}`},
		{EventID:"dims",TenantID:"t1",SessionID:"s2",ClientTS:12,EventName:"view",Dims:`{"campaign":"50%_off!"}`},
		{EventID:"wildcard",TenantID:"t1",SessionID:"s1",ClientTS:13,EventName:"50XXoff!"},
		{EventID:"foreign",TenantID:"t2",SessionID:"s1",ClientTS:14,EventName:"50%_off!"},
		{EventID:"outside",TenantID:"t1",SessionID:"s1",ClientTS:100,EventName:"50%_off!"},
	} {
		if err:=db.Create(&e).Error;err!=nil {t.Fatal(err)}
	}
	h:=&handler.QueryHandler{Svc:&service.QueryService{DB:db}}
	search:=url.QueryEscape("50%_off!")
	base:="/query?tenant_id=t1&from_ts=0&to_ts=50&page=true&sort=asc&search="+search
	for _,tc:=range []struct{suffix string;total int64;ids []string}{
		{"&limit=2",3,[]string{"name","payload"}},
		{"&limit=2&offset=2",3,[]string{"dims"}},
		{"&session_id=s1",2,[]string{"name","payload"}},
		{"&event_name=click",1,[]string{"payload"}},
	} {
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,base+tc.suffix,nil))
		var page struct{Items []model.Event;Total int64}
		if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&page)!=nil||page.Total!=tc.total||len(page.Items)!=len(tc.ids){t.Fatalf("status=%d total=%d items=%d",w.Code,page.Total,len(page.Items))}
		for i,id:=range tc.ids{if page.Items[i].EventID!=id{t.Fatal("unexpected search result")}}
	}
}
func TestEventTextSearchRejectsInvalidScopeBeforeQuery(t *testing.T) {
	h:=&handler.QueryHandler{}
	for _,qs:=range []string{"search=abc","tenant_id=t1&search=abc","tenant_id=t1&from_ts=0&to_ts=9999999999&search=abc","tenant_id=t1&from_ts=0&to_ts=20&search=%20","tenant_id=t1&from_ts=0&to_ts=20&search=abc&search=def","tenant_id=t1&from_ts=0&to_ts=20&search="+strings.Repeat("x",257)} {
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,"/query?"+qs,nil))
		if w.Code!=400{t.Fatalf("invalid search status=%d",w.Code)}
	}
}
