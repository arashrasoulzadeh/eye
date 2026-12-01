package service

import (
	"context"
	"testing"
	"sync"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestLiveSessionHub(t *testing.T) {
	hub := NewLiveSessionHub()

	// Test Update and Snapshot
	sess := &model.Session{ID: "s1", EventCount: 5, LastSeen: time.Now()}
	hub.Update(sess)

	snapshot := hub.Snapshot("s1")
	if snapshot == nil {
		t.Fatal("Snapshot returned nil")
	}
	if snapshot.EventCount != 5 {
		t.Errorf("EventCount = %d, want 5", snapshot.EventCount)
	}

	// Test non-existent session
	if hub.Snapshot("nonexistent") != nil {
		t.Error("expected nil for non-existent session")
	}

	// Test AddEvent and EventSnapshot
	event := &model.Event{EventID: "e1", SessionID: "s1", EventName: "click"}
	hub.AddEvent("s1", event)

	events := hub.EventSnapshot("s1", 50)
	if len(events) != 1 {
		t.Errorf("EventSnapshot len = %d, want 1", len(events))
	}
	if events[0].EventID != "e1" {
		t.Errorf("EventID = %s, want e1", events[0].EventID)
	}

	// Test multiple events and limit
	for i := 0; i < 105; i++ {
		hub.AddEvent("s1", &model.Event{EventID: string(rune(i)), SessionID: "s1"})
	}
	events = hub.EventSnapshot("s1", 100)
	if len(events) != 100 {
		t.Errorf("EventSnapshot len = %d, want 100", len(events))
	}

	// Test Subscribe and unsubscribe
	ch, unsub := hub.Subscribe("s1")
	select {
	case <-ch:
		t.Error("unexpected initial send")
	default:
	}
	unsub()

	// After unsubscribe, should not receive
	sess2 := &model.Session{ID: "s1", EventCount: 10}
	hub.Update(sess2)
	select {
	case <-ch:
		t.Error("received after unsubscribe")
	case <-time.After(10 * time.Millisecond):
		// expected
	}

	// Test SubscribeEvents
	ch2, unsub2 := hub.SubscribeEvents("s1")
	hub.AddEvent("s1", &model.Event{EventID: "new"})
	select {
	case evs := <-ch2:
		if len(evs) != 1 || evs[0].EventID != "new" {
			t.Errorf("unexpected event: %v", evs)
		}
	default:
		t.Error("expected event on channel")
	}
	unsub2()
}

func TestLiveSessionErasureEvictsCommittedNotifications(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err := repository.New(db).Migrate(); err != nil { t.Fatal(err) }
	hub := NewLiveSessionHub()
	for _, session := range []model.Session{{ID:"a",TenantID:"one"},{ID:"b",TenantID:"one"},{ID:"c",TenantID:"two"}} {
		if err := db.Create(&session).Error; err != nil { t.Fatal(err) }
	}
	for _, tenant := range []string{"one","two"} {
		if err := db.Create(&model.Tenant{ID:tenant,Name:tenant}).Error; err != nil { t.Fatal(err) }
	}
	sessionCh, unsub := hub.Subscribe("a")
	defer unsub()
	eventCh, unsubEvents := hub.SubscribeEvents("a")
	defer unsubEvents()
	q := &IngestQueue{DB:db,Sessions:hub,MinPerDrain:50}
	events := []*model.Event{
		{EventID:"e-a",SessionID:"a",TenantID:"one",EventName:"click",Dims:"{}",IngestTS:time.Now()},
		{EventID:"e-b",SessionID:"b",TenantID:"one",EventName:"click",Dims:"{}",IngestTS:time.Now()},
		{EventID:"e-c",SessionID:"c",TenantID:"two",EventName:"click",Dims:"{}",IngestTS:time.Now()},
	}
	if got,err:=q.EnqueueForSessions(events,true);err!=nil || len(got)!=3 { t.Fatalf("enqueue: %d %v",len(got),err) }
	if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
	if hub.Snapshot("a")==nil || len(hub.EventSnapshot("a",50))!=1 || len(sessionCh)!=1 || len(eventCh)!=1 { t.Fatal("missing initial live data") }
	svc:=&ComplianceService{DB:db,Sessions:hub}
	if err:=db.Migrator().DropTable(&model.ExperimentAssignment{});err!=nil { t.Fatal(err) }
	if _,err:=svc.EraseSession("a");err==nil { t.Fatal("expected erase failure") }
	if hub.Snapshot("a")==nil || len(sessionCh)!=1 || len(eventCh)!=1 { t.Fatal("failed erase evicted live data") }
	if err:=db.AutoMigrate(&model.ExperimentAssignment{});err!=nil { t.Fatal(err) }
	if _,err:=svc.EraseSession("a");err!=nil { t.Fatal(err) }
	if hub.Snapshot("a")!=nil || len(hub.EventSnapshot("a",50))!=0 { t.Fatal("erased cache remains") }
	if _,ok:=<-sessionCh;ok { t.Fatal("buffered session remained after erase") }
	if _,ok:=<-eventCh;ok { t.Fatal("buffered event remained after erase") }
	if hub.Snapshot("b")==nil || hub.Snapshot("c")==nil { t.Fatal("unrelated session evicted") }
	bCh,unsubB:=hub.SubscribeEvents("b")
	defer unsubB()
	hub.AddEvent("b",events[1])
	if _,err:=EraseTenantAnalyticsWithHub(context.Background(),db,"one",hub);err!=nil { t.Fatal(err) }
	if hub.Snapshot("b")!=nil || len(hub.EventSnapshot("b",50))!=0 { t.Fatal("tenant cache remains") }
	if _,ok:=<-bCh;ok { t.Fatal("tenant subscriber not cleared") }
	if hub.Snapshot("c")==nil || len(hub.EventSnapshot("c",50))!=1 { t.Fatal("other tenant evicted") }
}

func TestLiveSessionErasureWaitsForPublication(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err:=repository.New(db).Migrate();err!=nil { t.Fatal(err) }
	session:=&model.Session{ID:"s",TenantID:"t"}
	if err:=db.Create(session).Error;err!=nil { t.Fatal(err) }
	hub:=NewLiveSessionHub()
	unlock:=hub.lockPublication()
	started:=make(chan struct{})
	done:=make(chan error,1)
	go func(){
		close(started)
		_,err:=(&ComplianceService{DB:db,Sessions:hub}).EraseSession("s")
		done<-err
	}()
	<-started
	select {
	case err:=<-done:
		unlock()
		t.Fatalf("erase completed before publication: %v",err)
	case <-time.After(20*time.Millisecond):
	}
	// Simulate the last committed publisher, then release its lifecycle lock.
	hub.Update(session)
	hub.AddEvent("s",&model.Event{EventID:"old",TenantID:"t",SessionID:"s"})
	unlock()
	select {
	case err:=<-done:
		if err!=nil { t.Fatal(err) }
	case <-time.After(5*time.Second):
		t.Fatal("erase did not resume")
	}
	if hub.Snapshot("s")!=nil || len(hub.EventSnapshot("s",50))!=0 { t.Fatal("late publication survived erasure") }
}

func TestLiveSessionConcurrentSubscribersAndErasure(t *testing.T) {
	hub:=NewLiveSessionHub()
	var wg sync.WaitGroup
	for i:=0;i<4;i++ {
		wg.Add(1)
		go func(){
			defer wg.Done()
			for j:=0;j<100;j++ {
				ch,unsub:=hub.Subscribe("s")
				events,unsubEvents:=hub.SubscribeEvents("s")
				release:=hub.lockPublication()
				hub.Update(&model.Session{ID:"s",TenantID:"t"})
				hub.AddEvent("s",&model.Event{SessionID:"s",TenantID:"t"})
				release()
				select { case <-ch: default: }
				select { case <-events: default: }
				unsub()
				unsubEvents()
				_ = hub.EventSnapshot("s",50)
			}
		}()
	}
	for i:=0;i<100;i++ {
		release:=hub.lockErasure()
		hub.forgetTenant("t")
		release()
	}
	wg.Wait()
	release:=hub.lockErasure()
	hub.forgetSession("s")
	release()
	if hub.Snapshot("s")!=nil || len(hub.EventSnapshot("s",50))!=0 { t.Fatal("final erase failed") }
}
