package test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPIIRedactionBeforeDurableAdmissionAndAggregation(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	repo:=repository.New(db)
	if err:=repo.Migrate();err!=nil { t.Fatal(err) }
	if err:=db.Create(&model.Session{ID:"s",TenantID:"t"}).Error;err!=nil { t.Fatal(err) }
	q:=&service.IngestQueue{DB:db,MinPerDrain:50}
	syncIngest:=&service.IngestService{Repo:repo,Queue:q,PIIFields:[]string{"private_field"},DetectPII:true}
	streamIngest:=&service.StreamIngestPipeline{Repo:repo,Queue:q,PIIFields:[]string{"private_field"},DetectPII:true}
	for _,tc:=range []struct{id string;ingest func(string,[]map[string]any)(int,int)}{
		{"sync",syncIngest.IngestForTenant},{"stream",streamIngest.IngestForTenant},
	} {
		payload:=map[string]any{"email":"private-email-fixture","safe":"keep"}
		dims:=map[string]any{"private_field":"private-custom-fixture","nested":[]any{map[string]any{" access_token ":"private-token-fixture","city":"Amsterdam"}}}
		event:=map[string]any{"event_id":tc.id,"event_name":"click","session_id":"s","client_ts":float64(len(tc.id)),"payload":payload,"dims":dims}
		before,_:=json.Marshal(event)
		a,b:=tc.ingest("t",[]map[string]any{event})
		if a!=1||b!=0 { t.Fatalf("%s admission %d/%d",tc.id,a,b) }
		after,_:=json.Marshal(event)
		if string(before)!=string(after) { t.Fatal("redaction mutated caller data") }
		var pending model.PendingStreamEvent
		if err:=db.First(&pending,"event_id = ?",tc.id).Error;err!=nil { t.Fatal(err) }
		for _,secret:=range []string{"private-email-fixture","private-custom-fixture","private-token-fixture"} {
			if strings.Contains(pending.Payload,secret) { t.Fatal("sensitive value persisted in durable queue") }
		}
	}
	if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
	var rows []model.Event
	if err:=db.Find(&rows).Error;err!=nil { t.Fatal(err) }
	if len(rows)!=2 { t.Fatalf("materialized rows=%d",len(rows)) }
	for _,row:=range rows {
		var dims map[string]any
		if err:=json.Unmarshal([]byte(row.Dims),&dims);err!=nil { t.Fatal(err) }
		nested:=dims["nested"].([]any)[0].(map[string]any)
		if dims["private_field"]!="[REDACTED]"||nested[" access_token "]!="[REDACTED]"||nested["city"]!="Amsterdam"||!strings.Contains(row.Payload,"keep") { t.Fatal("redaction or safe dimension mismatch") }
	}
	var aggregates []model.AggregateCount
	if err:=db.Find(&aggregates).Error;err!=nil { t.Fatal(err) }
	if len(aggregates)==0 { t.Fatal("missing materialized aggregate") }
	for _,row:=range aggregates {
		if strings.Contains(row.DimsKey,"private-custom-fixture")||strings.Contains(row.DimsKey,"private-token-fixture") { t.Fatal("sensitive value persisted in aggregate key") }
	}
}

func TestConfiguredIdentityRedactionCoversCanonicalUserID(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil {t.Fatal(err)}
	pool,err:=db.DB()
	if err!=nil {t.Fatal(err)}
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	repo:=repository.New(db)
	if err:=repo.Migrate();err!=nil {t.Fatal(err)}
	if err:=db.Create(&model.Session{ID:"s",TenantID:"t"}).Error;err!=nil {t.Fatal(err)}
	q:=&service.IngestQueue{DB:db,MinPerDrain:50}
	fields:=[]string{" USER_ID "}
	a:=&service.IngestService{Repo:repo,Queue:q,PIIFields:fields}
	b:=&service.StreamIngestPipeline{Repo:repo,Queue:q,PIIFields:fields}
	for _,tc:=range []struct{id string;ts float64;ingest func(string,[]map[string]any)(int,int)}{
		{"sync-id",1,a.IngestForTenant},{"stream-id",2,b.IngestForTenant},
	} {
		event:=map[string]any{"event_id":tc.id,"event_name":"click","session_id":"s","client_ts":tc.ts,
			"user_id":"identity-top-fixture","userId":"identity-alias-fixture",
			"payload":map[string]any{"nested":map[string]any{"userId":"identity-payload-fixture"},"safe":"keep"},
			"dims":map[string]any{"userId":"identity-dim-fixture","city":"Amsterdam"}}
		accepted,rejected:=tc.ingest("t",[]map[string]any{event})
		if accepted!=1||rejected!=0 {t.Fatalf("admission %d/%d",accepted,rejected)}
		var pending model.PendingStreamEvent
		if err:=db.First(&pending,"event_id = ?",tc.id).Error;err!=nil {t.Fatal(err)}
		if strings.Contains(pending.Payload,"identity-") {t.Fatal("identity leaked into durable pending event")}
		if event["user_id"]!="identity-top-fixture" || fields[0]!=" USER_ID " {t.Fatal("privacy policy mutated caller data")}
	}
	legacy:=&service.IngestService{Repo:repo,Queue:q}
	accepted,rejected:=legacy.IngestForTenant("t",[]map[string]any{
		{"event_id":"legacy-id","event_name":"click","session_id":"s","client_ts":float64(3),"user_id":"known-user"},
		{"event_id":"redacted-id","event_name":"click","session_id":"s","client_ts":float64(4),"dims":map[string]any{"userId":"[REDACTED]"}},
	})
	if accepted!=2||rejected!=0 {t.Fatalf("legacy admission %d/%d",accepted,rejected)}
	if err:=q.Drain(context.Background());err!=nil {t.Fatal(err)}
	for _,id:=range []string{"sync-id","stream-id","legacy-id","redacted-id"} {
		var row model.Event
		if err:=db.First(&row,"event_id = ?",id).Error;err!=nil {t.Fatal(err)}
		if id=="legacy-id" {
			if row.UserID!="known-user" {t.Fatal("legacy identity changed")}
		} else if row.UserID!="" {t.Fatal("redacted identity persisted as a canonical user")}
		if id=="sync-id"||id=="stream-id" {
			if strings.Contains(row.Payload+row.Dims,"identity-")||!strings.Contains(row.Payload,"keep")||!strings.Contains(row.Dims,"Amsterdam")||!strings.Contains(row.Dims,"[REDACTED]") {t.Fatal("PII policy failed")}
		}
	}
}
