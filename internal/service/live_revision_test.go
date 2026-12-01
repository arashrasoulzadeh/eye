package service

import (
	"context"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestLiveSessionRevisionReconcilesRemoteErasure(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err:=repository.New(db).Migrate();err!=nil { t.Fatal(err) }
	ctx:=context.Background()
	local,remote:=NewLiveSessionHub(),NewLiveSessionHub()
	for _,hub:=range []*LiveSessionHub{local,remote} {
		if err:=hub.ReconcileLiveRevision(ctx,db);err!=nil { t.Fatal(err) }
	}
	for _,s:=range []model.Session{{ID:"a",TenantID:"t"},{ID:"b",TenantID:"t"},{ID:"c",TenantID:"other"}} {
		if err:=db.Create(&s).Error;err!=nil { t.Fatal(err) }
		for _,hub:=range []*LiveSessionHub{local,remote} {
			copy:=s
			hub.Update(&copy)
			hub.AddEvent(s.ID,&model.Event{SessionID:s.ID,TenantID:s.TenantID})
		}
	}
	ch,unsub:=remote.Subscribe("a")
	defer unsub()
	events,unsubEvents:=remote.SubscribeEvents("a")
	defer unsubEvents()
	remote.Update(&model.Session{ID:"a",TenantID:"t"})
	remote.AddEvent("a",&model.Event{SessionID:"a",TenantID:"t"})
	// Failed erasure must not publish a revision or invalidate remote data.
	if err:=db.Migrator().DropTable(&model.ExperimentAssignment{});err!=nil { t.Fatal(err) }
	svc:=&ComplianceService{DB:db,Sessions:local}
	if _,err:=svc.EraseSession("a");err==nil { t.Fatal("expected erase failure") }
	if err:=remote.ReconcileLiveRevision(ctx,db);err!=nil { t.Fatal(err) }
	if remote.Snapshot("a")==nil || len(ch)!=1 || len(events)!=1 { t.Fatal("rollback invalidated remote cache") }
	if err:=db.AutoMigrate(&model.ExperimentAssignment{});err!=nil { t.Fatal(err) }
	// Two commits without a poll must still be detected by the next poll.
	if _,err:=svc.EraseSession("a");err!=nil { t.Fatal(err) }
	if _,err:=svc.EraseSession("b");err!=nil { t.Fatal(err) }
	if local.Snapshot("a")!=nil || local.Snapshot("b")!=nil { t.Fatal("local cache not evicted") }
	if remote.Snapshot("a")==nil { t.Fatal("expected isolated remote cache until reconciliation") }
	if err:=remote.ReconcileLiveRevision(ctx,db);err!=nil { t.Fatal(err) }
	if remote.Snapshot("a")!=nil || remote.Snapshot("b")!=nil || remote.Snapshot("c")!=nil || len(remote.EventSnapshot("a",50))!=0 { t.Fatal("revision did not clear remote cache") }
	if _,ok:=<-ch;ok { t.Fatal("buffered session remained") }
	if _,ok:=<-events;ok { t.Fatal("buffered events remained") }
	var count int64
	if err:=db.Model(&model.LiveCacheRevision{}).Count(&count).Error;err!=nil || count!=1 { t.Fatalf("revision rows: %d %v",count,err) }
	remote.Update(&model.Session{ID:"c",TenantID:"other"})
	if err:=remote.ReconcileLiveRevision(ctx,db);err!=nil { t.Fatal(err) }
	if remote.Snapshot("c")==nil { t.Fatal("unchanged revision evicted valid data") }
	if err:=db.Migrator().DropTable(&model.LiveCacheRevision{});err!=nil { t.Fatal(err) }
	if err:=remote.ReconcileLiveRevision(ctx,db);err==nil { t.Fatal("expected revision read failure") }
	if remote.Snapshot("c")!=nil { t.Fatal("failed verification retained cache") }
}
