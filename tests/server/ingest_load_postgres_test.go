package test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type loadDrainErrorSink struct {
	t *testing.T
	count atomic.Int64
}
func (s *loadDrainErrorSink) Write(p []byte) (int,error) {
	s.count.Add(1)
	s.t.Logf("worker error: %s",p)
	return len(p),nil
}

// This test runs the real one-second worker loop, rather than a tight Drain
// loop. Use only a disposable database initialized by the integration workflow.
func TestPostgresIngestSustainedLoad(t *testing.T) {
	if os.Getenv("EYE_RUN_INGEST_LOAD") != "1" { t.Skip("opt in on a disposable integration database") }
	ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
	quotaMode := os.Getenv("EYE_LOAD_QUOTA_MODE")
	if quotaMode == "" { quotaMode = "disabled" }
	switch quotaMode {
	case "disabled":
	case "indexed_baseline", "indexed_triggers", "materialized":
		appURL = os.Getenv("INGEST_DATABASE_URL")
	default: t.Fatalf("unknown quota mode %q",quotaMode)
	}
	withQuota := quotaMode != "disabled"
	materialized := quotaMode == "materialized"
	if ownerURL == "" || appURL == "" { t.Fatal("both database URLs required") }
	owner, err := storage.OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: ownerURL})
	if err != nil { t.Fatal(err) }
	ownerPool, err := owner.DB()
	if err != nil { t.Fatal(err) }
	defer ownerPool.Close()
	app, err := storage.OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: appURL})
	if err != nil { t.Fatal(err) }
	appPool, err := app.DB()
	if err != nil { t.Fatal(err) }
	defer appPool.Close()
	appPool.SetMaxOpenConns(8)
	if materialized {
		if err:=storage.ValidateMaterializedQuotaUsage(app);err!=nil { t.Fatal(err) }
	}
	if withQuota {
		var tracking bool
		if err:=owner.Raw("SELECT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid=to_regclass('public.events') AND tgname='eye_monthly_event_usage_track' AND tgenabled IN ('O','A'))").Scan(&tracking).Error;err!=nil { t.Fatal(err) }
		if tracking != (quotaMode != "indexed_baseline") { t.Fatalf("unexpected tracking trigger state for %s: %v",quotaMode,tracking) }
	}
	var pending int64
	if err := owner.Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil || pending != 0 { t.Fatalf("load test requires an empty queue: %d %v", pending, err) }

	const producers, rounds = 4, 20
	batch := 50
	if raw := os.Getenv("EYE_LOAD_BATCH_EVENTS"); raw != "" {
		batch, err = strconv.Atoi(raw)
		if err != nil || batch < 1 || batch > 300 { t.Fatalf("invalid load batch %q",raw) }
	}
	expectedPerTenant := int64(batch * rounds)
	expected := int64(producers) * expectedPerTenant
	prefix := uuid.NewString()
	tenants := make([]string, producers)
	sessions := make([]string, producers)
	for i := range tenants {
		tenants[i] = fmt.Sprintf("%s-tenant-%d", prefix, i)
		sessions[i] = fmt.Sprintf("%s-session-%d", prefix, i)
	}
	defer func() {
		for _, table := range []any{&model.PendingStreamEvent{}, &model.IngestReceipt{}} {
			if err := owner.Where("event_id LIKE ?", prefix+"%").Delete(table).Error; err != nil { t.Errorf("cleanup: %v", err) }
		}
		for _, table := range []any{&model.Event{}, &model.EventBucket{}, &model.AggregateCount{}, &model.Session{}} {
			if err := owner.Where("tenant_id IN ?", tenants).Delete(table).Error; err != nil { t.Errorf("cleanup: %v", err) }
		}
		if withQuota {
			if err:=owner.Where("id IN ?",tenants).Delete(&model.Tenant{}).Error;err!=nil { t.Errorf("tenant cleanup: %v",err) }
		}
	}()
	for i := range tenants {
		if withQuota {
			if err:=owner.Create(&model.Tenant{ID:tenants[i],Name:tenants[i],MonthlyEventLimit:expectedPerTenant,MonthlyStorageLimit:expectedPerTenant*4}).Error;err!=nil { t.Fatal(err) }
		}
		if err := owner.Create(&model.Session{ID: sessions[i], TenantID: tenants[i], StartedAt: time.Now(), LastSeen: time.Now()}).Error; err != nil { t.Fatal(err) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	floor := 0
	if raw := os.Getenv("INGEST_DRAIN_MIN_EVENTS"); raw != "" {
		floor, err = strconv.Atoi(raw)
		if err != nil || floor < 0 || floor > 500 { t.Fatalf("invalid drain floor %q", raw) }
	}
	adaptive:=0
	if raw:=os.Getenv("INGEST_DRAIN_ADAPTIVE_MAX_EVENTS");raw!="" {
		adaptive,err=strconv.Atoi(raw)
		if err!=nil || (adaptive!=0 && (adaptive<500 || adaptive>2000)) { t.Fatalf("invalid adaptive cap %q",raw) }
	}
	workerCount:=1
	independentPools:=false
	if raw:=os.Getenv("EYE_LOAD_WORKERS");raw!="" {
		workerCount,err=strconv.Atoi(raw)
		if err!=nil || workerCount<1 || workerCount>4 { t.Fatalf("invalid worker count %q",raw) }
		independentPools=true
	}
	workers:=make([]*service.IngestQueue,0,workerCount)
	for i:=0;i<workerCount;i++ {
		workerDB:=app
		if independentPools {
			workerDB,err=storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:appURL})
			if err!=nil { t.Fatal(err) }
			pool,err:=workerDB.DB()
			if err!=nil { t.Fatal(err) }
			defer pool.Close()
			pool.SetMaxOpenConns(4)
			pool.SetMaxIdleConns(2)
		}
		workers=append(workers,&service.IngestQueue{DB:workerDB, SetTenantContext:storage.SetTenantContext,MinPerDrain:floor,AdaptiveMaxPerDrain:adaptive})
	}
	sink:=&loadDrainErrorSink{t:t}
	logger:=slog.New(slog.NewTextHandler(sink,&slog.HandlerOptions{Level:slog.LevelError}))
	done:=make(chan struct{})
	var workerWG sync.WaitGroup
	for _,worker:=range workers {
		workerWG.Add(1)
		go func(){defer workerWG.Done();worker.Run(ctx,logger)}()
	}
	go func(){workerWG.Wait();close(done)}()
	defer func(){cancel();<-done}()
	q := &service.IngestQueue{DB: app.WithContext(ctx), SetTenantContext: storage.SetTenantContext, EnforceQuotas:withQuota, MaterializedQuotaUsage:materialized}
	latencies := make([]time.Duration, 0, rounds*producers)
	var maxDepth int64
	var missedPacingIntervals int
	var roundElapsed time.Duration
	start := time.Now()
	fixtureIngestTS := start.UTC()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for round := 0; round < rounds; round++ {
		roundStart:=time.Now()
		type result struct { elapsed time.Duration; accepted int; err error }
		results := make(chan result, producers)
		var wg sync.WaitGroup
		for i := 0; i < producers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				events := make([]*model.Event, batch)
				for j := range events {
					id := fmt.Sprintf("%s-%d-%d-%d", prefix, round, i, j)
					events[j] = &model.Event{EventID: id, ContentHash: id, TenantID: tenants[i], SessionID: sessions[i], EventName: "click", Dims: "{}", Payload: "{}", ClientTS: time.Now().UnixMilli(), IngestTS: fixtureIngestTS}
				}
				begin := time.Now()
				var accepted []*model.Event
				var err error
				if withQuota { accepted,err=q.EnqueueForSessions(events,true) } else { accepted,err=q.Enqueue(events,true) }
				results <- result{time.Since(begin), len(accepted), err}
			}()
		}
		wg.Wait()
		close(results)
		for result := range results {
			if result.err != nil || result.accepted != batch { t.Fatalf("producer: %d %v", result.accepted, result.err) }
			latencies = append(latencies, result.elapsed)
		}
		if err := owner.WithContext(ctx).Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil { t.Fatal(err) }
		if pending > maxDepth { maxDepth = pending }
		roundElapsed=time.Since(roundStart)
		if roundElapsed>time.Second { missedPacingIntervals++ }
		select {
		case <-ctx.Done(): t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	admissionElapsed := time.Since(start)
	tailStart := time.Now()
	pendingAtEnd:=pending
	if err:=owner.WithContext(ctx).Model(&model.PendingStreamEvent{}).Count(&pendingAtEnd).Error;err!=nil { t.Fatal(err) }
	for {
		if err := owner.WithContext(ctx).Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil { t.Fatal(err) }
		if pending == 0 { break }
		select {
		case <-ctx.Done(): t.Fatalf("queue did not empty: %d: %v", pending, ctx.Err())
		case <-ticker.C:
		}
	}
	for _,worker:=range workers {
		if err:=worker.CheckReady(ctx);err!=nil { t.Fatal(err) }
	}
	finished:=time.Now()
	cancel()
	<-done
	if independentPools && sink.count.Load()!=0 { t.Fatalf("concurrent drain errors: %d",sink.count.Load()) }
	// Worker has stopped before verifying final counts or cleaning fixtures.
	sort.Slice(latencies, func(i,j int) bool { return latencies[i] < latencies[j] })
	p95 := latencies[(95*len(latencies)+99)/100-1]
	t.Logf("INGEST_LOAD quota_mode=%s drain_floor=%d adaptive_cap=%d workers=%d independent_pools=%t drain_errors=%d events=%d target_events_per_second=%d admission_seconds=%.3f admission_events_per_second=%.2f enqueue_p95_ms=%.3f sampled_peak_pending=%d pending_at_admission_end=%d tail_seconds=%.3f total_seconds=%.3f completed_events_per_second=%.2f rounds_over_one_second=%d", quotaMode, floor, adaptive, workerCount, independentPools, sink.count.Load(), expected, producers*batch, admissionElapsed.Seconds(), float64(expected)/admissionElapsed.Seconds(), float64(p95)/float64(time.Millisecond), maxDepth, pendingAtEnd, finished.Sub(tailStart).Seconds(), finished.Sub(start).Seconds(), float64(expected)/finished.Sub(start).Seconds(),missedPacingIntervals)
	for i, tenant := range tenants {
		if err := app.Transaction(func(tx *gorm.DB) error {
			if err := storage.SetTenantContext(tx, tenant); err != nil { return err }
			var count int64
			if err := tx.Model(&model.Event{}).Where("tenant_id = ?", tenant).Count(&count).Error; err != nil { return err }
			if count != expectedPerTenant { return fmt.Errorf("event count %d", count) }
			var session model.Session
			if err := tx.First(&session, "id = ?", sessions[i]).Error; err != nil { return err }
			if session.EventCount != expectedPerTenant { return fmt.Errorf("session count %d", session.EventCount) }
			aggregate, err := service.GetAggregateCount(tx, tenant, "click", "{}")
			if err != nil { return err }
			if aggregate != expectedPerTenant { return fmt.Errorf("aggregate count %d", aggregate) }
			if err := tx.Model(&model.EventBucket{}).Where("tenant_id = ? AND bucket = ?", tenant, "minute").Select("COALESCE(SUM(count),0)").Scan(&count).Error; err != nil { return err }
			if count != expectedPerTenant { return fmt.Errorf("bucket count %d", count) }
			return nil
		}); err != nil { t.Fatal(err) }
	}
	if err := owner.Model(&model.IngestReceipt{}).Where("event_id LIKE ?", prefix+"%").Count(&pending).Error; err != nil || pending != expected { t.Fatalf("receipt count %d: %v", pending, err) }
	if withQuota {
		for _,tenant:=range tenants {
			usage,err:=(&service.UsageService{DB:owner}).Current(tenant,fixtureIngestTS)
			if err!=nil || usage.EventCount!=expectedPerTenant || usage.StorageBytes!=expectedPerTenant*4 { t.Fatalf("quota usage: %+v %v",usage,err) }
			if quotaMode!="indexed_baseline" {
				var summary struct{ EventCount,StorageBytes int64 }
				if err:=owner.Raw("SELECT COALESCE(SUM(event_count),0) AS event_count,COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?",tenant).Scan(&summary).Error;err!=nil { t.Fatal(err) }
				if summary.EventCount!=expectedPerTenant || summary.StorageBytes!=expectedPerTenant*4 { t.Fatalf("summary mismatch: %+v",summary) }
			}
		}
		// Check the exact boundary using the same scoped admission path.
		overflow:=&model.Event{EventID:prefix+"-overflow",TenantID:tenants[0],SessionID:sessions[0],EventName:"click",Dims:"{}",Payload:"{}",IngestTS:fixtureIngestTS}
		if got,err:=(&service.IngestQueue{DB:app,SetTenantContext:storage.SetTenantContext,EnforceQuotas:true,MaterializedQuotaUsage:materialized}).EnqueueForSessions([]*model.Event{overflow},true);err!=nil||len(got)!=0 { t.Fatalf("quota overflow: %d %v",len(got),err) }
	}
}
