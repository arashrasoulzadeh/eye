package test

import (
	"testing"
	"context"
	"encoding/json"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func newComplianceTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Tenant{}, &model.Session{}, &model.Event{}, &model.IngestReceipt{}, &model.LiveCacheRevision{}, &model.PendingStreamEvent{}, &model.CohortMembership{}, &model.ExperimentAssignment{}, &model.EventBucket{}, &model.AggregateCount{}, &model.IntelligenceInference{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestComplianceServiceEraseSessionDeletesEventsAndSession(t *testing.T) {
	db := newComplianceTestDB(t)
	svc := &service.ComplianceService{DB: db}

	db.Create(&model.Session{ID: "s1", TenantID: "t1"})
	db.Create(&model.Event{EventID: "e1", SessionID: "s1", TenantID: "t1", EventName: "click"})
	db.Create(&model.Event{EventID: "e2", SessionID: "s1", TenantID: "t1", EventName: "click"})

	// A different session must survive untouched.
	db.Create(&model.Session{ID: "s2", TenantID: "t1"})
	db.Create(&model.Event{EventID: "e3", SessionID: "s2", TenantID: "t1", EventName: "click"})

	deleted, err := svc.EraseSession("s1")
	if err != nil {
		t.Fatalf("erase: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("expected 2 events deleted, got %d", deleted)
	}

	var sessionCount int64
	db.Model(&model.Session{}).Where("id = ?", "s1").Count(&sessionCount)
	if sessionCount != 0 {
		t.Fatalf("expected session s1 to be gone, found %d", sessionCount)
	}

	var eventCount int64
	db.Model(&model.Event{}).Where("session_id = ?", "s1").Count(&eventCount)
	if eventCount != 0 {
		t.Fatalf("expected s1's events to be gone, found %d", eventCount)
	}

	var otherSession model.Session
	if err := db.First(&otherSession, "id = ?", "s2").Error; err != nil {
		t.Fatalf("expected s2 to survive: %v", err)
	}
	var otherEventCount int64
	db.Model(&model.Event{}).Where("session_id = ?", "s2").Count(&otherEventCount)
	if otherEventCount != 1 {
		t.Fatalf("expected s2's event to survive, found %d", otherEventCount)
	}
}

func TestComplianceServiceEraseUnknownSessionErrors(t *testing.T) {
	db := newComplianceTestDB(t)
	svc := &service.ComplianceService{DB: db}

	_, err := svc.EraseSession("does-not-exist")
	if err != service.ErrSessionNotFound {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestComplianceErasureRemovesPendingAndReceiptIdentities(t *testing.T) {
	db := newComplianceTestDB(t)
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	for _, session := range []model.Session{{ID:"a",TenantID:"tenant"},{ID:"b",TenantID:"tenant"},{ID:"c",TenantID:"other"}} {
		if err := db.Create(&session).Error; err != nil { t.Fatal(err) }
	}
	q := &service.IngestQueue{DB:db}
	ctx := context.Background()
	event := func(id,sid,tenant string)*model.Event {
		return &model.Event{EventID:id,SessionID:sid,TenantID:tenant,EventName:"click",Dims:"{}",IngestTS:time.Now()}
	}
	persisted := event("a-persisted","a","tenant")
	if got,err:=q.EnqueueForSessions([]*model.Event{persisted},true);err!=nil || len(got)!=1 { t.Fatalf("enqueue: %d %v",len(got),err) }
	if err := q.Drain(ctx); err != nil { t.Fatal(err) }
	pending := event("a-pending","a","tenant")
	if got,err:=q.EnqueueForSessions([]*model.Event{pending,event("b-pending","b","tenant"),event("c-pending","c","other")},true);err!=nil || len(got)!=3 { t.Fatalf("enqueue: %d %v",len(got),err) }
	legacy := event("a-legacy","a","tenant")
	payload,err := json.Marshal(legacy)
	if err != nil { t.Fatal(err) }
	if err := db.Create(&model.PendingStreamEvent{EventID:legacy.EventID,Payload:string(payload)}).Error;err!=nil { t.Fatal(err) }
	if err := db.Create(&model.IngestReceipt{EventID:legacy.EventID,TenantID:"tenant",AcceptedAt:time.Now()}).Error;err!=nil { t.Fatal(err) }
	if err := db.Create(&model.CohortMembership{CohortID:"cohort",SessionID:"a"}).Error;err!=nil { t.Fatal(err) }
	if err := db.Create(&model.ExperimentAssignment{ExperimentID:"experiment",SessionID:"a"}).Error;err!=nil { t.Fatal(err) }
	svc := &service.ComplianceService{DB:db}
	if err := db.Migrator().DropTable(&model.ExperimentAssignment{});err!=nil { t.Fatal(err) }
	if _,err:=svc.EraseSession("a");err==nil { t.Fatal("expected rollback") }
	var count int64
	if err:=db.Model(&model.PendingStreamEvent{}).Where("event_id = ?",pending.EventID).Count(&count).Error;err!=nil || count!=1 { t.Fatalf("rollback: %d %v",count,err) }
	if err:=db.AutoMigrate(&model.ExperimentAssignment{});err!=nil { t.Fatal(err) }
	if err:=db.Create(&model.ExperimentAssignment{ExperimentID:"experiment",SessionID:"a"}).Error;err!=nil { t.Fatal(err) }
	if deleted,err:=svc.EraseSessionContext(ctx,"a");err!=nil || deleted!=1 { t.Fatalf("erase: %d %v",deleted,err) }
	for _, table:=range []any{&model.Event{},&model.PendingStreamEvent{},&model.IngestReceipt{}} {
		if err:=db.Model(table).Where("event_id LIKE ?","a-%").Count(&count).Error;err!=nil || count!=0 { t.Fatalf("remaining %T: %d %v",table,count,err) }
	}
	for _, table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
		if err:=db.Model(table).Where("event_id IN ?",[]string{"b-pending","c-pending"}).Count(&count).Error;err!=nil || count!=2 { t.Fatalf("unrelated %T: %d %v",table,count,err) }
	}
	for _, table:=range []any{&model.CohortMembership{},&model.ExperimentAssignment{}} {
		if err:=db.Model(table).Where("session_id = ?","a").Count(&count).Error;err!=nil || count!=0 { t.Fatalf("remaining %T: %d %v",table,count,err) }
	}
	if got,err:=q.EnqueueForSessions([]*model.Event{pending},true);err!=nil || len(got)!=0 { t.Fatalf("stale session: %d %v",len(got),err) }
}

func TestSessionErasureRemovesAttributableInferenceSnapshots(t *testing.T) {
	db := newComplianceTestDB(t)
	session := model.Session{ID:"erase",TenantID:"a",UserID:"user-a"}
	if err:=db.Create(&session).Error;err!=nil{t.Fatal(err)}
	if err:=db.Create(&model.Session{ID:"keep",TenantID:"a",UserID:"user-b"}).Error;err!=nil{t.Fatal(err)}
	if err:=db.Create(&model.Event{EventID:"raw",TenantID:"a",SessionID:"erase"}).Error;err!=nil{t.Fatal(err)}
	if err:=db.Create(&model.IngestReceipt{EventID:"expired-raw",TenantID:"a",SessionID:"erase",AcceptedAt:time.Now()}).Error;err!=nil{t.Fatal(err)}
	for _,row:=range []model.IntelligenceInference{
		{TenantID:"a",Kind:"event",EntityID:"raw"},
		{TenantID:"a",Kind:"event",EntityID:"expired-raw"},
		{TenantID:"a",Kind:"session",EntityID:"erase"},
		{TenantID:"a",Kind:"user",EntityID:"user-a"},
		{TenantID:"a",Kind:"session",EntityID:"keep"},
		{TenantID:"a",Kind:"user",EntityID:"user-b"},
		{TenantID:"b",Kind:"event",EntityID:"raw"},
		{TenantID:"b",Kind:"session",EntityID:"erase"},
		{TenantID:"b",Kind:"user",EntityID:"user-a"},
	}{
		if err:=db.Create(&row).Error;err!=nil{t.Fatal(err)}
	}
	if _,err:=(&service.ComplianceService{DB:db}).EraseSession("erase");err!=nil{t.Fatal(err)}
	var count int64
	if err:=db.Model(&model.IntelligenceInference{}).Where("tenant_id = ?","a").Count(&count).Error;err!=nil||count!=2{t.Fatalf("target snapshots remaining: %d %v",count,err)}
	if err:=db.Model(&model.IntelligenceInference{}).Where("tenant_id = ? AND entity_id IN ?","a",[]string{"keep","user-b"}).Count(&count).Error;err!=nil||count!=2{t.Fatalf("unrelated snapshots removed: %d %v",count,err)}
	if err:=db.Model(&model.IntelligenceInference{}).Where("tenant_id = ?","b").Count(&count).Error;err!=nil||count!=3{t.Fatalf("foreign snapshots removed: %d %v",count,err)}
}
