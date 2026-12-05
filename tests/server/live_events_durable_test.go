package test

import (
	"bufio"
	"context"
	"encoding/json"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDurableLiveEventReplayAcrossWorkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	writer, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	reader, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	for _, db := range []*gorm.DB{writer,reader} {
		pool, err := db.DB()
		if err != nil { t.Fatal(err) }
		t.Cleanup(func(){ _ = pool.Close() })
	}
	if err := writer.AutoMigrate(&model.Event{}, &model.Session{}, &model.PendingStreamEvent{}, &model.IngestReceipt{}, &model.EventBucket{}, &model.AggregateCount{}, &model.LiveCacheRevision{}); err != nil { t.Fatal(err) }
	for _, s := range []model.Session{{ID:"a",TenantID:"tenant-a",EventCount:5},{ID:"b",TenantID:"tenant-b"}} {
		if err := writer.Create(&s).Error; err != nil { t.Fatal(err) }
	}
	q := &service.IngestQueue{DB:writer, MinPerDrain:50}
	commit := func(id, tenant, session string, ts int64) {
		t.Helper()
		ev := &model.Event{EventID:id, TenantID:tenant, SessionID:session, EventName:"click", ClientTS:ts, IngestTS:time.Now(), Payload:"{}",Dims:"{}"}
		if got, err := q.EnqueueForSessions([]*model.Event{ev},true); err != nil || len(got)!=1 { t.Fatalf("enqueue %v %v",got,err) }
		if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
	}
	server := httptest.NewServer(&handler.LiveEventsHandler{DB:reader, PollInterval:20*time.Millisecond})
	defer server.Close()
	client := &http.Client{Timeout:5*time.Second}
	openWithFilter := func(cursor, filter string) (*http.Response,*bufio.Scanner) {
		t.Helper()
		req, err := http.NewRequest("GET",server.URL+"?mode=durable&tenant_id=tenant-a&session_id=a"+filter,nil)
		if err != nil { t.Fatal(err) }
		if cursor != "" { req.Header.Set("Last-Event-ID",cursor) }
		res,err := client.Do(req)
		if err != nil { t.Fatal(err) }
		if res.StatusCode != 200 { res.Body.Close();t.Fatalf("status %d",res.StatusCode) }
		if res.Header.Get("X-Eye-Live-Mode")!="durable-events-v1" || res.Header.Get("X-Eye-Live-Checkpoint-Version")!="2" { res.Body.Close();t.Fatal("missing durable acknowledgement") }
		t.Cleanup(func(){ _ = res.Body.Close() })
		return res,bufio.NewScanner(res.Body)
	}
	open := func(cursor string) (*http.Response,*bufio.Scanner) { return openWithFilter(cursor,"") }
	type frame struct { ID,Kind,Reason string; Events []model.Event }
	next := func(scanner *bufio.Scanner) frame {
		t.Helper()
		var result frame
		for scanner.Scan() {
			line := scanner.Text()
			if v,ok:=strings.CutPrefix(line,"id: ");ok { result.ID=v }
			if v,ok:=strings.CutPrefix(line,"event: ");ok { result.Kind=v }
			if v,ok:=strings.CutPrefix(line,"data: ");ok {
				var payload struct { Events []model.Event `json:"events"`; Reason string `json:"reason"` }
				if err:=json.Unmarshal([]byte(v),&payload);err!=nil { t.Fatal(err) }
				result.Events=payload.Events
				result.Reason=payload.Reason
				return result
			}
		}
		t.Fatalf("stream ended: %v",scanner.Err())
		return frame{}
	}
	first, initial := open("")
	defer first.Body.Close()
	baseline:=next(initial)
	if baseline.ID=="" || len(baseline.Events)!=0 { t.Fatalf("baseline: %+v",baseline) }
	first.Body.Close()

	// Older checkpoints cannot verify erasure revisions. Force reconciliation.
	legacyJSON,err:=json.Marshal(map[string]any{"v":1,"t":"tenant-a","s":"a","n":5})
	if err!=nil { t.Fatal(err) }
	legacy,legacyFrames:=open(base64.RawURLEncoding.EncodeToString(legacyJSON))
	defer legacy.Body.Close()
	if f:=next(legacyFrames);f.Kind!="reset-required" || f.Reason!="checkpoint_unavailable" { t.Fatalf("legacy checkpoint: %+v",f) }
	legacy.Body.Close()
	filtered, filteredInitial := openWithFilter("","&from_ts=1500")
	defer filtered.Body.Close()
	filteredBaseline:=next(filteredInitial)
	filtered.Body.Close()

	// Backdated client timestamps and unrelated tenants cannot change
	// durable publication order or cause missed notifications.
	commit("a-1","tenant-a","a",2000)
	commit("b-1","tenant-b","b",3000)
	commit("a-2","tenant-a","a",1000)
	res, replay := open(baseline.ID)
	defer res.Body.Close()
	page:=next(replay)
	if len(page.Events)!=2 || page.Events[0].EventID!="a-1" || page.Events[1].EventID!="a-2" || page.ID==baseline.ID { t.Fatalf("replay: %+v",page) }
	var rows []model.Event
	if err:=reader.Where("tenant_id = ?", "tenant-a").Order("live_sequence").Find(&rows).Error;err!=nil { t.Fatal(err) }
	if len(rows)!=2 || rows[0].LiveSequence!=6 || rows[1].LiveSequence!=7 { t.Fatalf("persisted sequence: %+v",rows) }
	res.Body.Close()
	filteredReplay,filteredFrames:=openWithFilter(filteredBaseline.ID,"&from_ts=1500")
	defer filteredReplay.Body.Close()
	filteredPage:=next(filteredFrames)
	if len(filteredPage.Events)!=1 || filteredPage.Events[0].EventID!="a-1" || filteredPage.ID==filteredBaseline.ID { t.Fatalf("filtered replay: %+v",filteredPage) }
	filteredReplay.Body.Close()
	for _, suffix := range []string{"&from_ts=1000","&to_ts=2000","&tenant_id=tenant-b"} {
		req,err:=http.NewRequest("GET",server.URL+"?mode=durable&tenant_id=tenant-a&session_id=a"+suffix,nil)
		if err!=nil { t.Fatal(err) }
		if suffix=="&tenant_id=tenant-b" { req.URL.RawQuery="mode=durable&tenant_id=tenant-b&session_id=a&from_ts=1500" }
		req.Header.Set("Last-Event-ID",filteredPage.ID)
		response,err:=client.Do(req)
		if err!=nil { t.Fatal(err) }
		response.Body.Close()
		if response.StatusCode!=http.StatusBadRequest { t.Fatalf("changed checkpoint scope %s: %d",suffix,response.StatusCode) }
	}

	// Expired or erased events must never be silently skipped on resume.
	if err:=writer.Where("event_id = ?", "a-1").Delete(&model.Event{}).Error;err!=nil { t.Fatal(err) }
	gap, missed := open(baseline.ID)
	defer gap.Body.Close()
	if f:=next(missed);f.Kind!="reset-required" || len(f.Events)!=0 { t.Fatalf("expected explicit gap: %+v",f) }
	gap.Body.Close()

	// An erasure that affects already delivered events must invalidate the
	// previous checkpoint even when the remaining sequence is contiguous.
	active, activeFrames := open(page.ID)
	defer active.Body.Close()
	if f:=next(activeFrames); f.ID!=page.ID || f.Kind!="" { t.Fatalf("resume baseline: %+v", f) }
	if err:=writer.Transaction(func(tx *gorm.DB) error {
		if err:=tx.Where("event_id = ?", "a-2").Delete(&model.Event{}).Error;err!=nil { return err }
		return tx.Create(&model.LiveCacheRevision{ID:1, Revision:"erasure-1"}).Error
	});err!=nil { t.Fatal(err) }
	if f:=next(activeFrames); f.Kind!="reset-required" { t.Fatalf("connected erasure: %+v",f) }
	active.Body.Close()
	afterErasure, afterFrames := open(page.ID)
	defer afterErasure.Body.Close()
	if f:=next(afterFrames); f.Kind!="reset-required" { t.Fatalf("disconnected erasure: %+v",f) }
	afterErasure.Body.Close()

	fresh, freshFrames := open("")
	defer fresh.Body.Close()
	freshBaseline:=next(freshFrames)
	if freshBaseline.ID=="" || freshBaseline.ID==page.ID || freshBaseline.Kind!="" { t.Fatalf("new baseline: %+v",freshBaseline) }
	fresh.Body.Close()

	// A previously scoped checkpoint for a deleted session must deliver a
	// reset rather than an opaque HTTP error that leaves browser state stale.
	if err:=writer.Where("id = ?", "a").Delete(&model.Session{}).Error;err!=nil { t.Fatal(err) }
	deleted, deletedFrames := open(freshBaseline.ID)
	defer deleted.Body.Close()
	if f:=next(deletedFrames); f.Kind!="reset-required" || f.Reason!="session_unavailable" || len(f.Events)!=0 { t.Fatalf("deleted session: %+v",f) }
	deleted.Body.Close()

	req,err:=http.NewRequest("GET",server.URL+"?mode=durable&tenant_id=tenant-a&session_id=a",nil)
	if err!=nil { t.Fatal(err) }
	res,err=client.Do(req)
	if err!=nil { t.Fatal(err) }
	defer res.Body.Close()
	if res.StatusCode!=http.StatusNotFound || res.Header.Get("X-Eye-Live-Checkpoint-Version")!="2" { t.Fatalf("fresh deleted session status: %d",res.StatusCode) }
}
