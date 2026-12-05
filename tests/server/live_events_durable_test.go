package test

import (
	"bufio"
	"context"
	"encoding/json"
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
	if err := writer.AutoMigrate(&model.Event{}, &model.Session{}, &model.PendingStreamEvent{}, &model.IngestReceipt{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil { t.Fatal(err) }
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
	open := func(cursor string) (*http.Response,*bufio.Scanner) {
		t.Helper()
		req, err := http.NewRequest("GET",server.URL+"?mode=durable&tenant_id=tenant-a&session_id=a",nil)
		if err != nil { t.Fatal(err) }
		if cursor != "" { req.Header.Set("Last-Event-ID",cursor) }
		res,err := client.Do(req)
		if err != nil { t.Fatal(err) }
		if res.StatusCode != 200 { res.Body.Close();t.Fatalf("status %d",res.StatusCode) }
		if res.Header.Get("X-Eye-Live-Mode")!="durable-events-v1" { res.Body.Close();t.Fatal("missing durable acknowledgement") }
		t.Cleanup(func(){ _ = res.Body.Close() })
		return res,bufio.NewScanner(res.Body)
	}
	type frame struct { ID,Kind string; Events []model.Event }
	next := func(scanner *bufio.Scanner) frame {
		t.Helper()
		var result frame
		for scanner.Scan() {
			line := scanner.Text()
			if v,ok:=strings.CutPrefix(line,"id: ");ok { result.ID=v }
			if v,ok:=strings.CutPrefix(line,"event: ");ok { result.Kind=v }
			if v,ok:=strings.CutPrefix(line,"data: ");ok {
				var payload struct { Events []model.Event `json:"events"` }
				if err:=json.Unmarshal([]byte(v),&payload);err!=nil { t.Fatal(err) }
				result.Events=payload.Events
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

	// Expired or erased events must never be silently skipped on resume.
	if err:=writer.Where("event_id = ?", "a-1").Delete(&model.Event{}).Error;err!=nil { t.Fatal(err) }
	gap, missed := open(baseline.ID)
	defer gap.Body.Close()
	if f:=next(missed);f.Kind!="reset-required" || len(f.Events)!=0 { t.Fatalf("expected explicit gap: %+v",f) }
}
