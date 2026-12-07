package test

import (
	"bytes"
	"strings"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"fmt"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func newIngestHandlerTestDB(t *testing.T) *gorm.DB {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	r := repository.New(db)
	if err := r.Migrate(); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestIngestHandlerAcceptsValidEvent(t *testing.T) {
	db := newIngestHandlerTestDB(t)
	db.Create(&model.Session{ID: "s1", TenantID: "t1"})
	h := &handler.IngestHandler{Svc: &service.IngestService{Repo: repository.New(db)}}

	body, _ := json.Marshal(map[string]any{
		"events": []map[string]any{
			{"event_id": "e1", "event_name": "click", "client_ts": float64(1), "payload": map[string]any{}, "dims": map[string]any{}, "session_id": "s1"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/ingest", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var resp map[string]int
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp["accepted"] != 1 || resp["rejected"] != 0 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestIngestHandlerRejectsUnknownSession(t *testing.T) {
	db := newIngestHandlerTestDB(t)
	h := &handler.IngestHandler{Svc: &service.IngestService{Repo: repository.New(db)}}

	body, _ := json.Marshal(map[string]any{
		"events": []map[string]any{
			{"event_id": "e1", "event_name": "click", "client_ts": float64(1), "payload": map[string]any{}, "dims": map[string]any{}, "session_id": "missing"},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/ingest", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var resp map[string]int
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp["accepted"] != 0 || resp["rejected"] != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestIngestHandlerRejectsMalformedJSON(t *testing.T) {
	db := newIngestHandlerTestDB(t)
	h := &handler.IngestHandler{Svc: &service.IngestService{Repo: repository.New(db)}}

	req := httptest.NewRequest(http.MethodPost, "/ingest", bytes.NewReader([]byte("not json")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestAuthenticatedIngestRechecksTenantAtAdmission(t *testing.T) {
	for _, stream := range []bool{false,true} {
		t.Run(map[bool]string{false:"regular",true:"stream"}[stream], func(t *testing.T) {
			db := newIngestHandlerTestDB(t)
			pool, err := db.DB()
			if err != nil { t.Fatal(err) }
			defer pool.Close()
			if err := db.Create(&[]model.Session{{ID:"own",TenantID:"a"},{ID:"foreign",TenantID:"b"}}).Error; err != nil { t.Fatal(err) }
			q := &service.IngestQueue{DB:db}
			var svc handler.Ingester = &service.IngestService{Repo:repository.New(db),Queue:q}
			if stream { svc = &service.StreamIngestPipeline{Repo:repository.New(db),Queue:q} }
			// Simulate a stale authorization lookup. The service must not
			// admit the foreign session even after middleware verification.
			h := handler.TenantIngestAuth("admin",func(tenant,key string)bool{return tenant=="a"&&key=="client"},func(string)(string,bool){return "a",true},&handler.IngestHandler{Svc:svc})
			body := `{"events":[{"event_id":"foreign-event","session_id":"foreign","event_name":"click","client_ts":1},{"event_id":"own-event","session_id":"own","event_name":"click","client_ts":2}]}`
			req := httptest.NewRequest(http.MethodPost,"/ingest",strings.NewReader(body))
			req.Header.Set("x-api-key","client")
			w := httptest.NewRecorder()
			h.ServeHTTP(w,req)
			var result map[string]int
			if err := json.Unmarshal(w.Body.Bytes(),&result); err != nil || w.Code!=200 || result["accepted"]!=1 || result["rejected"]!=1 { t.Fatalf("unexpected result: %d %s %v",w.Code,w.Body.String(),err) }
			if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
			var count int64
			if err := db.Model(&model.Event{}).Where("tenant_id = ?", "b").Count(&count).Error; err != nil || count!=0 { t.Fatalf("foreign events: %d %v",count,err) }
			if err := db.Model(&model.Event{}).Where("tenant_id = ?", "a").Count(&count).Error; err != nil || count!=1 { t.Fatalf("own events: %d %v",count,err) }
		})
	}
}

func TestIngestRequestSizeAndTrailingJSON(t *testing.T) {
	db := newIngestHandlerTestDB(t)
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	h := handler.TenantIngestAuth("admin",func(string,string)bool{return true},func(string)(string,bool){return "a",true},&handler.IngestHandler{Svc:&service.IngestService{Repo:repository.New(db)}})
	for _, tc := range []struct{ header,key,body string; want int }{
		{"x-api-key","client",strings.Repeat(" ",(4<<20)+1),413},
		{"x-admin-key","admin",`{"events":[]}`+strings.Repeat(" ",4<<20),413},
		{"x-admin-key","admin",`{"events":[]} {"events":[]}`,400},
	} {
		req := httptest.NewRequest(http.MethodPost,"/ingest",strings.NewReader(tc.body))
		req.Header.Set(tc.header,tc.key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w,req)
		if w.Code!=tc.want { t.Fatalf("status %d want %d",w.Code,tc.want) }
	}
}

func TestIngestHTTPPreservesLargeIntegerJSON(t *testing.T) {
	for _, stream := range []bool{false,true} {
		t.Run(map[bool]string{false:"regular",true:"stream"}[stream],func(t *testing.T){
			db:=newIngestHandlerTestDB(t)
			pool,err:=db.DB()
			if err!=nil{t.Fatal(err)}
			defer pool.Close()
			if err:=db.Create(&model.Session{ID:"precision-session",TenantID:"t"}).Error;err!=nil{t.Fatal(err)}
			if err:=db.Create(&model.Schema{TenantID:"t",Name:"precision",Version:1,Definition:`{"type":"object","properties":{"large":{"type":"number"}},"required":["large"]}`}).Error;err!=nil{t.Fatal(err)}
			q:=&service.IngestQueue{DB:db}
			var svc handler.Ingester=&service.IngestService{Repo:repository.New(db),Queue:q,SchemaMode:"reject"}
			if stream{svc=&service.StreamIngestPipeline{Repo:repository.New(db),Queue:q,SchemaMode:"reject"}}
			h:=handler.TenantIngestAuth("admin",func(tenant,key string)bool{return tenant=="t"&&key=="client"},func(string)(string,bool){return "t",true},&handler.IngestHandler{Svc:svc})
			body:=`{"events":[{"event_id":"precision","session_id":"precision-session","event_name":"precision","client_ts":123,"event_version":1,"payload":{"large":9007199254740993,"nested":[-9007199254740993,9223372036854775807,18446744073709551615],"safe":1.0,"decimal":1.25},"dims":{"large":9007199254740995}}]}`
			req:=httptest.NewRequest(http.MethodPost,"/ingest",strings.NewReader(body))
			req.Header.Set("x-api-key","client")
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,req)
			var counts map[string]int
			if err:=json.Unmarshal(w.Body.Bytes(),&counts);err!=nil||w.Code!=200||counts["accepted"]!=1||counts["rejected"]!=0{t.Fatalf("admission: %d %s %v",w.Code,w.Body.String(),err)}
			if err:=q.Drain(context.Background());err!=nil{t.Fatal(err)}
			var row model.Event
			if err:=db.First(&row,"event_id = ?","precision").Error;err!=nil{t.Fatal(err)}
			if row.Payload!=`{"decimal":1.25,"large":9007199254740993,"nested":[-9007199254740993,9223372036854775807,18446744073709551615],"safe":1}`||row.Dims!=`{"large":9007199254740995}`||row.ClientTS!=123||row.EventVersion!=1{t.Fatalf("payload/dimensions changed: %s %s",row.Payload,row.Dims)}
			// Equivalent safe-number spellings retain the existing content hash.
			safe:=`{"events":[{"event_id":"safe-a","session_id":"precision-session","event_name":"safe","client_ts":124,"payload":{"n":1.0}},{"event_id":"safe-b","session_id":"precision-session","event_name":"safe","client_ts":124,"payload":{"n":1}}]}`
			req=httptest.NewRequest(http.MethodPost,"/ingest",strings.NewReader(safe))
			req.Header.Set("x-api-key","client")
			w=httptest.NewRecorder()
			h.ServeHTTP(w,req)
			if err:=json.Unmarshal(w.Body.Bytes(),&counts);err!=nil||w.Code!=200||counts["accepted"]!=1||counts["rejected"]!=1{t.Fatalf("safe dedup: %d %s %v",w.Code,w.Body.String(),err)}
		})
	}
}

func TestVersionedSchemaModeAcrossIngestRoutes(t *testing.T) {
	for _, stream := range []bool{false,true} {
		t.Run(map[bool]string{false:"regular",true:"stream"}[stream],func(t *testing.T){
			db:=newIngestHandlerTestDB(t)
			pool,err:=db.DB()
			if err!=nil{t.Fatal(err)}
			defer pool.Close()
			if err:=db.Create(&model.Session{ID:"schema-session",TenantID:"t"}).Error;err!=nil{t.Fatal(err)}
			schemas:=[]model.Schema{
				{ID:"one",TenantID:"t",Name:"versioned",Version:1,Definition:`{"type":"object","required":["old"]}`},
				{ID:"two",TenantID:"t",Name:"versioned",Version:2,Definition:`{"type":"object","required":["new"]}`},
				{ID:"foreign",TenantID:"other",Name:"versioned",Version:3,Definition:`{"type":"object"}`},
				{ID:"duplicate-a",TenantID:"t",Name:"ambiguous",Version:1,Definition:`{"type":"object"}`},
				{ID:"duplicate-b",TenantID:"t",Name:"ambiguous",Version:1,Definition:`{"type":"object"}`},
				{ID:"broken",TenantID:"t",Name:"broken",Version:1,Definition:"not json"},
			}
			if err:=db.Create(&schemas).Error;err!=nil{t.Fatal(err)}
			q:=&service.IngestQueue{DB:db}
			for i,tc:=range []struct{mode,name,version,payload string;want int}{
				{"reject_versioned","versioned","",`{"old":true}`,1},
				{"reject_versioned","versioned",`,"event_version":2`,`{"new":true}`,1},
				{"reject_versioned","versioned",`,"event_version":1`,`{"new":true}`,0},
				{"reject_versioned","versioned",`,"event_version":3`,`{}`,0},
				{"reject_versioned","versioned",`,"event_version":1.5`,`{"old":true}`,0},
				{"reject_versioned","versioned",`,"event_version":"1"`,`{"old":true}`,0},
				{"reject_versioned","versioned",`,"event_version":null`,`{"old":true}`,0},
				{"reject_versioned","unknown","",`{}`,0},
				{"reject_versioned","ambiguous","",`{}`,0},
				{"reject_versioned","broken","",`{}`,0},
				{"reject","versioned","",`{"new":true}`,1},
				{"reject","unknown","",`{}`,1},
				{"off","versioned","",`{}`,1},
			}{
				var svc handler.Ingester=&service.IngestService{Repo:repository.New(db),Queue:q,SchemaMode:tc.mode}
				if stream{svc=&service.StreamIngestPipeline{Repo:repository.New(db),Queue:q,SchemaMode:tc.mode}}
				h:=handler.TenantIngestAuth("admin",func(tenant,key string)bool{return tenant=="t"&&key=="client"},func(string)(string,bool){return "t",true},&handler.IngestHandler{Svc:svc})
				id:=fmt.Sprintf("schema-event-%d",i)
				body:=fmt.Sprintf(`{"events":[{"event_id":%q,"session_id":"schema-session","event_name":%q,"client_ts":%d%s,"payload":%s}]}`,id,tc.name,i+1,tc.version,tc.payload)
				req:=httptest.NewRequest(http.MethodPost,"/ingest",strings.NewReader(body))
				req.Header.Set("x-api-key","client")
				w:=httptest.NewRecorder()
				h.ServeHTTP(w,req)
				var counts map[string]int
				if err:=json.Unmarshal(w.Body.Bytes(),&counts);err!=nil||w.Code!=200||counts["accepted"]!=tc.want||counts["rejected"]!=1-tc.want{t.Fatalf("case %d: %d %s %v",i,w.Code,w.Body.String(),err)}
				var receipts int64
				if err:=db.Model(&model.IngestReceipt{}).Where("event_id = ?",id).Count(&receipts).Error;err!=nil||receipts!=int64(tc.want){t.Fatalf("case %d: receipts=%d err=%v",i,receipts,err)}
			}
		})
	}
}
