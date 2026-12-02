package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Destructive fault injection is limited to the two exact, labelled
// disposable containers created by the dedicated Actions fixture.
func TestPostgresPhysicalPrimaryPromotion(t *testing.T) {
	primary, standby := os.Getenv("EYE_TEST_HA_PRIMARY"), os.Getenv("EYE_TEST_HA_STANDBY")
	label := os.Getenv("EYE_TEST_HA_LABEL")
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("EYE_TEST_MATERIALIZED_QUOTA") != "1" || primary == "" || standby == "" {
		t.Skip("disposable synchronous physical-replication fixture required")
	}
	if primary == standby || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(primary) ||
		!regexp.MustCompile("^[a-f0-9]{64}$").MatchString(standby) || !regexp.MustCompile("^eye-ha-[a-f0-9]{16}$").MatchString(label) {
		t.Fatal("invalid fixture identifiers")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	docker := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil { return "", fmt.Errorf("docker %s: %w: %s", args[0], err, out) }
		return strings.TrimSpace(string(out)), nil
	}
	for _, c := range []string{primary, standby} {
		got, err := docker("inspect", "--format", `{{index .Config.Labels "eye.ha.fixture"}}`, c)
		if err != nil || got != label { t.Fatalf("unowned fixture container: %v", err) }
	}
	sql := func(c, query string) string {
		t.Helper()
		got, err := docker("exec", c, "psql", "-U", "eye", "-d", "eye", "-At", "-v", "ON_ERROR_STOP=1", "-c", query)
		if err != nil { t.Fatal(err) }
		return got
	}
	if sql(primary, "SELECT pg_is_in_recovery()") != "f" || sql(standby, "SELECT pg_is_in_recovery()") != "t" {
		t.Fatal("fixture is not primary plus physical standby")
	}
	if sql(primary, "SELECT count(*) FROM pg_stat_replication WHERE application_name='eye_standby' AND sync_state='sync' AND state='streaming'") != "1" ||
		sql(primary, "SHOW synchronous_commit") != "remote_apply" {
		t.Fatal("test requires synchronous remote_apply replication before admission")
	}
	runtime, worker := restartTestWorker(t, ctx)
	db := runtime.WithContext(ctx)
	id := uuid.NewString()
	if err := db.Create(&model.Tenant{ID:id, Name:id, MonthlyEventLimit:8, MonthlyStorageLimit:32}).Error; err != nil { t.Fatal(err) }
	if err := db.Create(&model.Session{ID:id,TenantID:id}).Error; err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	events := make([]*model.Event, 5)
	for i := range events {
		key := fmt.Sprintf("%s-%d", id, i)
		events[i] = &model.Event{EventID:key, ContentHash:key, TenantID:id, SessionID:id,
			EventName:"click", Dims:"{}", Payload:"{}", IngestTS:now, ClientTS:now.UnixMilli()}
	}
	admit := func(batch []*model.Event, want int) {
		t.Helper()
		got, err := worker.EnqueueForSessions(batch,true)
		if err != nil || len(got)!=want { t.Fatalf("admission: got %d want %d: %v",len(got),want,err) }
	}
	verifyOnConnection := func(db *gorm.DB, raw, pending int64) {
		t.Helper()
		// Fresh GORM statement for every query, retaining the pinned connection.
		fresh := func() *gorm.DB { return db.Session(&gorm.Session{NewDB:true}) }
		for _, item := range []struct{table any; filter, value string; want int64}{
			{&model.Event{},"tenant_id = ?",id,raw},
			{&model.PendingStreamEvent{},"event_id LIKE ?",id+"-%",pending},
			{&model.IngestReceipt{},"tenant_id = ?",id,raw+pending},
		} {
			var count int64
			if err:=fresh().Model(item.table).Where(item.filter,item.value).Count(&count).Error;err!=nil||count!=item.want{
				t.Fatalf("%T: count=%d want=%d err=%v",item.table,count,item.want,err)
			}
		}
		var session model.Session
		if err:=fresh().First(&session,"id = ?",id).Error;err!=nil||session.EventCount!=raw{t.Fatalf("session count=%d want=%d: %v",session.EventCount,raw,err)}
		for _,table:=range []any{&model.AggregateCount{},&model.EventBucket{}} {
			q:=fresh().Model(table).Where("tenant_id = ?",id)
			if _,ok:=table.(*model.EventBucket);ok{q=q.Where("bucket = ?","minute")}
			var count int64
			if err:=q.Select("COALESCE(SUM(count),0)").Scan(&count).Error;err!=nil||count!=raw{t.Fatalf("%T sum=%d want=%d: %v",table,count,raw,err)}
		}
		var usage struct{EventCount,StorageBytes int64}
		if err:=fresh().Raw("SELECT COALESCE(SUM(event_count),0) AS event_count, COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?",id).Scan(&usage).Error;err!=nil||usage.EventCount!=raw||usage.StorageBytes!=raw*4{t.Fatalf("quota usage=%+v want=%d/%d: %v",usage,raw,raw*4,err)}
	}
	// An idle runtime connection can still report 57P01 once after the
	// standby is promoted. Probe and verify on the same pinned connection;
	// never replace the original pool or retry a mutation here.
	verify := func(raw, pending int64) {
		t.Helper()
		probeCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		for {
			err := db.WithContext(probeCtx).Connection(func(conn *gorm.DB) error {
				var inRecovery bool
				if err := conn.Session(&gorm.Session{NewDB:true}).Raw("SELECT pg_is_in_recovery()").Scan(&inRecovery).Error; err != nil { return err }
				if inRecovery { t.Fatal("runtime connected to a read-only standby") }
				verifyOnConnection(conn, raw, pending)
				return nil
			})
			if err == nil { return }
			select {
			case <-probeCtx.Done(): t.Fatalf("runtime pool failed to recover: %v", err)
			case <-time.After(100*time.Millisecond):
			}
		}
	}
	admit(events[:2],2)
	if err:=worker.Drain(ctx);err!=nil{t.Fatal(err)}
	if err:=worker.CheckReady(ctx);err!=nil{t.Fatal(err)}
	admit(events[2:4],2)
	verify(2,2)
	// All acknowledged transactions must be visible on the standby before loss.
	if sql(standby,"SELECT count(*) FROM ingest_receipts WHERE tenant_id='"+id+"'")!="4" ||
		sql(standby,"SELECT count(*) FROM pending_stream_events WHERE event_id LIKE '"+id+"-%'")!="2" {
		t.Fatal("standby did not apply acknowledged admission")
	}
	started:=time.Now()
	if _,err:=docker("kill","--signal","KILL",primary);err!=nil{t.Fatal(err)}
	outage, stop:=context.WithTimeout(ctx,5*time.Second)
	err:=worker.Drain(outage)
	stop()
	if err==nil{t.Fatal("worker drained with no writable primary")}
	if err:=worker.CheckReady(ctx);err==nil{t.Fatal("worker remained ready")}
	if _,err:=docker("exec",standby,"psql","-U","eye","-d","eye","-v","ON_ERROR_STOP=1","-c","SELECT pg_promote(true,30)");err!=nil{t.Fatal(err)}
	if sql(standby,"SELECT pg_is_in_recovery()")!="f"{t.Fatal("standby did not promote")}
	if got,err:=docker("inspect","--format","{{.State.Running}}",primary);err!=nil||got!="false"{t.Fatal("old primary is not fenced")}
	// Never replace runtime/ingest pools. Their multi-host read-write DSNs
	// must select the promoted node on reconnect.
	for {
		if err:=worker.Drain(ctx);err==nil{break}
		select{case <-ctx.Done():t.Fatal("original worker did not reconnect");case <-time.After(200*time.Millisecond):}
	}
	if err:=worker.CheckReady(ctx);err!=nil{t.Fatal(err)}
	verify(4,0)
	admit(events[:4],0)
	admit(events[4:],1)
	verify(4,1)
	if err:=worker.Drain(ctx);err!=nil{t.Fatal(err)}
	verify(5,0)
	admit(events,0)
	verify(5,0)
	t.Logf("PHYSICAL_PROMOTION acknowledged_before_loss=4 pending_recovered=2 fresh_after_promotion=1 receipts=5 duplicates=0 elapsed_ms=%d",time.Since(started).Milliseconds())
}
