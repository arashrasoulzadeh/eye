package test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestReplayHandlerReplaysRange(t *testing.T) {
	db, r := newReplayTestDB(t)
	db.Create(&model.Session{ID: "s1", TenantID: "t1"})
	ingest := &service.IngestService{Repo: r}
	ingest.Ingest([]map[string]any{
		{"event_id": "e1", "session_id": "s1", "event_name": "click", "client_ts": float64(1000), "payload": map[string]any{}, "dims": map[string]any{}},
	})

	h := &handler.ReplayHandler{Svc: &service.ReplayService{DB: db, Ingest: ingest}}
	req := httptest.NewRequest(http.MethodPost, "/replay", bytes.NewBufferString(`{"tenant_id":"t1","from_ts":0,"to_ts":2000}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() == "" {
		t.Fatal("expected a json body")
	}
}

func TestReplayHandlerRejectsMissingTenant(t *testing.T) {
	db, r := newReplayTestDB(t)
	ingest := &service.IngestService{Repo: r}
	h := &handler.ReplayHandler{Svc: &service.ReplayService{DB: db, Ingest: ingest}}
	req := httptest.NewRequest(http.MethodPost, "/replay", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestReplayHandlerDurableAdmissionPreservesQuotaAndLiveSequence(t *testing.T) {
	db,repo:=newReplayTestDB(t)
	for _,tenant:=range []model.Tenant{{ID:"t1",MonthlyEventLimit:2},{ID:"t2"}} {
		if err:=db.Create(&tenant).Error;err!=nil { t.Fatal(err) }
	}
	for _,session:=range []model.Session{{ID:"s1",TenantID:"t1"},{ID:"s2",TenantID:"t2"}} {
		if err:=db.Create(&session).Error;err!=nil { t.Fatal(err) }
	}
	q:=&service.IngestQueue{DB:db,EnforceQuotas:true,MinPerDrain:50}
	ingest:=&service.IngestService{Repo:repo,Queue:q}
	for _,item:=range []struct{tenant,session,event string}{{"t1","s1","original"},{"t2","s2","other"}} {
		a,b:=ingest.IngestForTenant(item.tenant,[]map[string]any{{"event_id":item.event,"session_id":item.session,"event_name":"click","client_ts":float64(1000),"payload":map[string]any{},"dims":map[string]any{}}})
		if a!=1 || b!=0 { t.Fatalf("original admission: %d %d",a,b) }
	}
	if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
	h:=&handler.ReplayHandler{Svc:&service.ReplayService{DB:db,Ingest:ingest}}
	post:=func(operation string) service.ReplayResult {
		t.Helper()
		req:=httptest.NewRequest(http.MethodPost,"/replay",bytes.NewBufferString(fmt.Sprintf(`{"tenant_id":"t1","from_ts":0,"to_ts":2000,"operation_id":%q}`,operation)))
		rec:=httptest.NewRecorder()
		h.ServeHTTP(rec,req)
		var result service.ReplayResult
		if rec.Code!=http.StatusOK || json.Unmarshal(rec.Body.Bytes(),&result)!=nil { t.Fatalf("replay response: %d %s",rec.Code,rec.Body.String()) }
		return result
	}
	first:=post("operation-one")
	if first.Replayed!=1 || first.Rejected!=0 || first.OperationID!="operation-one" { t.Fatalf("admission: %+v",first) }
	if err:=db.Model(&model.Tenant{}).Where("id = ?","t1").Update("monthly_event_limit",10).Error;err!=nil { t.Fatal(err) }
	second:=post("operation-one")
	if second.Replayed!=0 || second.Rejected!=1 { t.Fatalf("pending duplicate: %+v",second) }
	if err:=db.Model(&model.Tenant{}).Where("id = ?","t1").Update("monthly_event_limit",2).Error;err!=nil { t.Fatal(err) }
	limited:=post("operation-two")
	if limited.Replayed!=0 || limited.Rejected!=1 { t.Fatalf("pending quota bypass: %+v",limited) }
	var n int64
	if err:=db.Model(&model.Event{}).Where("tenant_id = ?","t1").Count(&n).Error;err!=nil || n!=1 { t.Fatalf("replay wrote outside queue: %d %v",n,err) }
	if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
	var rows []model.Event
	if err:=db.Where("tenant_id = ?","t1").Order("live_sequence ASC").Find(&rows).Error;err!=nil { t.Fatal(err) }
	if len(rows)!=2 || rows[0].LiveSequence!=1 || rows[1].LiveSequence!=2 || rows[1].Source!="replay" || rows[1].EventID=="original" || rows[1].ClientTS!=1000 {
		t.Fatalf("durable replay rows: %+v",rows)
	}
	if err:=db.Model(&model.Tenant{}).Where("id = ?","t1").Update("monthly_event_limit",10).Error;err!=nil { t.Fatal(err) }
	if result:=post("operation-one");result.Replayed!=0 || result.Rejected!=1 { t.Fatalf("committed duplicate: %+v",result) }
	if err:=db.Model(&model.Event{}).Where("tenant_id = ?","t2").Count(&n).Error;err!=nil || n!=1 { t.Fatalf("foreign tenant changed: %d %v",n,err) }
	if err:=db.Model(&model.IngestReceipt{}).Where("tenant_id = ?","t1").Count(&n).Error;err!=nil || n!=2 { t.Fatalf("receipt count: %d %v",n,err) }
}

func TestReplayHandlerRejectsOversizeSelectionWithoutPartialAdmission(t *testing.T) {
	db,repo:=newReplayTestDB(t)
	if err:=db.Create(&model.Session{ID:"s1",TenantID:"t1"}).Error;err!=nil { t.Fatal(err) }
	for i:=0;i<=service.MaxReplayEvents;i++ {
		row:=model.Event{EventID:fmt.Sprintf("old-%d",i),TenantID:"t1",SessionID:"s1",EventName:"click",ClientTS:int64(i),Source:"client",Payload:"{}",Dims:"{}"}
		if err:=db.Create(&row).Error;err!=nil { t.Fatal(err) }
	}
	h:=&handler.ReplayHandler{Svc:&service.ReplayService{DB:db,Ingest:&service.IngestService{Repo:repo,Queue:&service.IngestQueue{DB:db}}}}
	rec:=httptest.NewRecorder()
	h.ServeHTTP(rec,httptest.NewRequest(http.MethodPost,"/replay",bytes.NewBufferString(`{"tenant_id":"t1","from_ts":0,"to_ts":999999}`)))
	if rec.Code!=http.StatusUnprocessableEntity { t.Fatalf("oversize status %d %s",rec.Code,rec.Body.String()) }
	var n int64
	if err:=db.Model(&model.PendingStreamEvent{}).Count(&n).Error;err!=nil || n!=0 { t.Fatalf("oversize partially admitted: %d %v",n,err) }
	for _,body:=range []string{`{"tenant_id":"t1","from_ts":2,"to_ts":1}`,`{"tenant_id":"t1","from_ts":0,"to_ts":100,"operation_id":"invalid operation"}`} {
		rec:=httptest.NewRecorder()
		h.ServeHTTP(rec,httptest.NewRequest(http.MethodPost,"/replay",bytes.NewBufferString(body)))
		if rec.Code!=http.StatusBadRequest { t.Fatalf("invalid range or id: %d",rec.Code) }
	}
}
