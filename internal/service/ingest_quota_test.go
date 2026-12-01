package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestIngestQueueAtomicQuotaIncludesPendingAndPersisted(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err:=db.AutoMigrate(&model.Tenant{},&model.Session{},&model.Event{},&model.IngestReceipt{},&model.PendingStreamEvent{},&model.EventBucket{},&model.AggregateCount{});err!=nil { t.Fatal(err) }
	for _,tenant:=range []model.Tenant{{ID:"a",MonthlyEventLimit:3,MonthlyStorageLimit:12},{ID:"b"}} {
		if err:=db.Create(&tenant).Error;err!=nil { t.Fatal(err) }
		if err:=db.Create(&model.Session{ID:tenant.ID,TenantID:tenant.ID}).Error;err!=nil { t.Fatal(err) }
	}
	now:=time.Date(2026,12,10,12,0,0,0,time.UTC)
	event:=func(id,tenant,payload string,when time.Time)*model.Event {
		return &model.Event{EventID:id,TenantID:tenant,SessionID:tenant,EventName:"click",Payload:payload,Dims:"{}",IngestTS:when,ContentHash:id}
	}
	// Four bytes, despite two Unicode characters.
	if err:=db.Create(event("persisted","a","é",now)).Error;err!=nil { t.Fatal(err) }
	q:=&IngestQueue{DB:db,EnforceQuotas:true,MinPerDrain:50}
	first:=event("pending","a","é",now)
	if got,err:=q.EnqueueForSessions([]*model.Event{first},true);err!=nil||len(got)!=1 { t.Fatalf("first: %d %v",len(got),err) }
	// The duplicate provisionally occupies the last slot; it must not
	// prevent the subsequent unique event from using that slot.
	last:=event("last","a","é",now)
	got,err:=q.EnqueueForSessions([]*model.Event{first,last,event("overflow","a","",now),event("other","b","large payload",now)},true)
	if err!=nil||len(got)!=2||got[0]!=last||got[1].TenantID!="b" { t.Fatalf("mixed quota: %v %v",got,err) }
	if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
	if got,err:=q.EnqueueForSessions([]*model.Event{event("after-drain","a","",now)},true);err!=nil||len(got)!=0 { t.Fatalf("drain released capacity: %d %v",len(got),err) }
	if got,err:=q.EnqueueForSessions([]*model.Event{event("next-month","a","é",now.AddDate(0,1,0))},true);err!=nil||len(got)!=1 { t.Fatalf("month boundary: %d %v",len(got),err) }
	usage,err:=(&UsageService{DB:db}).Current("a",now)
	if err!=nil||usage.EventCount!=3||usage.StorageBytes!=12 { t.Fatalf("persisted usage: %+v %v",usage,err) }
	var receipts int64
	if err:=db.Model(&model.IngestReceipt{}).Where("event_id IN ?",[]string{"overflow","after-drain"}).Count(&receipts).Error;err!=nil||receipts!=0 { t.Fatalf("rejected receipts: %d %v",receipts,err) }
}

func TestIngestQueueAtomicQuotaStorageAndRollback(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err:=db.AutoMigrate(&model.Tenant{},&model.Session{},&model.Event{},&model.IngestReceipt{},&model.PendingStreamEvent{});err!=nil { t.Fatal(err) }
	if err:=db.Create(&model.Tenant{ID:"a",MonthlyStorageLimit:8}).Error;err!=nil { t.Fatal(err) }
	if err:=db.Create(&model.Session{ID:"s",TenantID:"a"}).Error;err!=nil { t.Fatal(err) }
	q:=&IngestQueue{DB:db,EnforceQuotas:true}
	now:=time.Now().UTC()
	event:=func(id,payload string)*model.Event{return &model.Event{EventID:id,TenantID:"a",SessionID:"s",IngestTS:now,Payload:payload,Dims:"{}"}}
	// Reject oversized rows without consuming a receipt, but keep later
	// fitting rows. An insert failure must roll the entire request back.
	if err:=db.Exec("CREATE TRIGGER reject_quota_fixture BEFORE INSERT ON pending_stream_events WHEN NEW.event_id = 'fail' BEGIN SELECT RAISE(ABORT, 'fixture failure'); END").Error;err!=nil { t.Fatal(err) }
	if _,err:=q.EnqueueForSessions([]*model.Event{event("one","é"),event("fail","é")},false);err==nil { t.Fatal("expected queue insert failure") }
	var count int64
	if err:=db.Model(&model.IngestReceipt{}).Count(&count).Error;err!=nil||count!=0 { t.Fatalf("rollback receipts: %d %v",count,err) }
	if err:=db.Exec("DROP TRIGGER reject_quota_fixture").Error;err!=nil { t.Fatal(err) }
	events:=[]*model.Event{event("too-big","123456789"),event("one","é"),event("two","é"),event("overflow","")}
	got,err:=q.EnqueueForSessions(events,false)
	if err!=nil||len(got)!=2||got[0]!=events[1]||got[1]!=events[2] { t.Fatalf("storage quota: %v %v",got,err) }
	// Confirm that legacy pending rows lacking receipt ownership are
	// attributed from their valid payload and included in quota usage.
	for _,id:=range []string{"one","two"} {
		if err:=db.Model(&model.IngestReceipt{}).Where("event_id = ?",id).Update("tenant_id","").Error;err!=nil { t.Fatal(err) }
		if err:=db.Model(&model.PendingStreamEvent{}).Where("event_id = ?",id).Updates(map[string]any{"quota_tenant_id":nil,"quota_month":nil,"quota_bytes":nil}).Error;err!=nil { t.Fatal(err) }
	}
	if got,err:=q.EnqueueForSessions([]*model.Event{event("legacy-overflow","")},false);err!=nil||len(got)!=0 { t.Fatalf("legacy quota: %d %v",len(got),err) }
	for _,id:=range []string{"too-big","overflow","legacy-overflow"} {
		if err:=db.Model(&model.IngestReceipt{}).Where("event_id = ?",id).Count(&count).Error;err!=nil||count!=0 { t.Fatal(fmt.Sprintf("unexpected receipt %s",id)) }
	}
}


func TestIndexedQuotaUsageMatchesLegacyAndCountOnly(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err:=db.AutoMigrate(&model.Event{},&model.IngestReceipt{},&model.PendingStreamEvent{});err!=nil { t.Fatal(err) }
	now:=time.Date(2026,12,10,12,0,0,0,time.UTC)
	event:=func(id,tenant string,when time.Time)*model.Event {
		return &model.Event{EventID:id,TenantID:tenant,IngestTS:when,Payload:"é",Dims:"{}"}
	}
	for i:=0;i<5;i++ {
		if err:=db.Create(event(fmt.Sprintf("raw-%d",i),"a",now)).Error;err!=nil { t.Fatal(err) }
	}
	q:=&IngestQueue{DB:db}
	pending:=[]*model.Event{event("new","a",now),event("legacy","a",now),event("old","a",now.AddDate(0,-1,0)),event("other","b",now)}
	if got,err:=q.Enqueue(pending,false);err!=nil||len(got)!=4 { t.Fatalf("seed: %d %v",len(got),err) }
	var row model.PendingStreamEvent
	if err:=db.First(&row,"event_id = ?","new").Error;err!=nil { t.Fatal(err) }
	if row.QuotaTenantID==nil||*row.QuotaTenantID!="a"||row.QuotaMonth==nil||*row.QuotaMonth!=quotaKey(pending[0]).month.Unix()||row.QuotaBytes==nil||*row.QuotaBytes!=4 { t.Fatalf("wrong metadata: %+v",row) }
	if err:=db.Model(&model.PendingStreamEvent{}).Where("event_id = ?","legacy").Updates(map[string]any{"quota_tenant_id":nil,"quota_month":nil,"quota_bytes":nil}).Error;err!=nil { t.Fatal(err) }
	key:=quotaKey(pending[0])
	check:=func(limit int64,includeBytes bool,wantCount,wantBytes int64) {
		t.Helper()
		count,bytes,err:=currentQueueUsage(db,key,limit,includeBytes)
		if err!=nil||count!=wantCount||bytes!=wantBytes { t.Fatalf("usage: %d %d %v; want %d %d",count,bytes,err,wantCount,wantBytes) }
	}
	check(20,true,7,28)
	check(2,false,4,0)
	// Modern damaged payloads retain the known admission-time charge.
	if err:=db.Model(&model.PendingStreamEvent{}).Where("event_id = ?","new").Update("payload","not-json").Error;err!=nil { t.Fatal(err) }
	check(20,true,7,28)
	// A damaged legacy row has no reliable byte charge: fail closed.
	if err:=db.Model(&model.PendingStreamEvent{}).Where("event_id = ?","legacy").Update("payload","not-json").Error;err!=nil { t.Fatal(err) }
	if _,_,err:=currentQueueUsage(db,key,20,true);err==nil { t.Fatal("unaccountable attributed legacy row accepted") }
}
