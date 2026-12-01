package test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestPostgresIngestQueueCounters(t *testing.T) {
	ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("DATABASE_URL and RLS_DATABASE_URL are required")
	}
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
	appPool.SetMaxOpenConns(4)
	prefix := uuid.NewString()
	tenants := []string{prefix+"-a", prefix+"-b"}
	sessions := []string{prefix+"-sa", prefix+"-sb"}
	now := time.Now()
	ids := make([]string, 0, 100)
	for i := 0; i < 100; i++ { ids = append(ids, fmt.Sprintf("%s-%03d", prefix, i)) }
	defer func() {
		if err := owner.Where("event_id IN ?", ids).Delete(&model.PendingStreamEvent{}).Error; err != nil { t.Errorf("queue cleanup: %v", err) }
		if err := owner.Where("event_id IN ?", ids).Delete(&model.IngestReceipt{}).Error; err != nil { t.Errorf("receipt cleanup: %v", err) }
		for _, table := range []any{&model.Event{}, &model.EventBucket{}, &model.AggregateCount{}, &model.Session{}} {
			if err := owner.Where("tenant_id IN ?", tenants).Delete(table).Error; err != nil { t.Errorf("cleanup: %v", err) }
		}
	}()
	for i, tenant := range tenants {
		if err := owner.Create(&model.Session{ID: sessions[i], TenantID: tenant, StartedAt: now, LastSeen: now}).Error; err != nil { t.Fatal(err) }
	}
	q := &service.IngestQueue{DB: app, SetTenantContext: storage.SetTenantContext}
	for group, tenant := range tenants {
		events := make([]*model.Event, 0, 50)
		for i := 0; i < 50; i++ {
			events = append(events, &model.Event{EventID: ids[group*50+i], TenantID: tenant, SessionID: sessions[group], EventName: "click", Dims: "{}", Payload: "{}", ClientTS: 1000, IngestTS: now})
		}
		// Concurrent retries must not over-report acceptance.
		type result struct { count int; err error }
		results := make(chan result, 4)
		var producers sync.WaitGroup
		for i := 0; i < 4; i++ {
			producers.Add(1)
			go func() {
				defer producers.Done()
				accepted, err := q.Enqueue(events, group == 0)
				results <- result{len(accepted), err}
			}()
		}
		producers.Wait()
		close(results)
		total := 0
		for result := range results {
			if result.err != nil { t.Fatal(result.err) }
			total += result.count
		}
		if total != 50 { t.Fatalf("concurrent accepted count: %d", total) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	// Independent workers share the durable queue via SKIP LOCKED.
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			worker := &service.IngestQueue{DB: app, SetTenantContext: storage.SetTenantContext}
			for j := 0; j < 100; j++ {
				if err := worker.Drain(ctx); err != nil { results <- err; return }
				var pending int64
				if err := owner.WithContext(ctx).Model(&model.PendingStreamEvent{}).Where("event_id IN ?", ids).Count(&pending).Error; err != nil { results <- err; return }
				if pending == 0 { results <- nil; return }
				select {
				case <-ctx.Done(): results <- ctx.Err(); return
				case <-time.After(5*time.Millisecond):
				}
			}
			results <- fmt.Errorf("queue did not drain within cycle limit")
		}()
	}
	var workerErr error
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil { workerErr = err }
	}
	if workerErr != nil { t.Fatal(workerErr) }
	t.Logf("Drained 100 events with PostgreSQL and RLS using two workers in %s (excludes enqueue)", time.Since(start))
	for i, id := range ids {
		group := i / 50
		retry := &model.Event{EventID: id, TenantID: tenants[group], SessionID: sessions[group], EventName: "click", IngestTS: time.Now()}
		if got, err := q.Enqueue([]*model.Event{retry}, true); err != nil || len(got) != 0 { t.Fatalf("post-drain retry: %d %v", len(got), err) }
	}
	var receipts int64
	if err := owner.Model(&model.IngestReceipt{}).Where("event_id IN ?", ids).Count(&receipts).Error; err != nil || receipts != 100 { t.Fatalf("receipt count: %d %v", receipts, err) }
	for i, tenant := range tenants {
		if err := app.Transaction(func(tx *gorm.DB) error {
			if err := storage.SetTenantContext(tx, tenant); err != nil { return err }
			var session model.Session
			if err := tx.First(&session, "id = ?", sessions[i]).Error; err != nil { return err }
			if session.EventCount != 50 { t.Errorf("session count: %d", session.EventCount) }
			var count int64
			if err := tx.Model(&model.Event{}).Where("event_id IN ?", ids).Count(&count).Error; err != nil { return err }
			if count != 50 { t.Errorf("tenant-visible count: %d", count) }
			want := int64(0)
			if i == 0 { want = 50 }
			got, err := service.GetAggregateCount(tx, tenant, "click", "{}")
			if err != nil { return err }
			if got != want { t.Errorf("aggregate count: %d want %d", got, want) }
			var bucket model.EventBucket
			if err := tx.Where("tenant_id = ? AND event_name = ? AND bucket = ? AND bucket_start = ?", tenant, "click", "minute", 0).First(&bucket).Error; err != nil { return err }
			if bucket.Count != 50 { t.Errorf("bucket count: %d", bucket.Count) }
			return nil
		}); err != nil { t.Fatal(err) }
	}
}
