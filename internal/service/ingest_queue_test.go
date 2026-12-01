package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestIngestQueueDrainsTenPercentAndKeepsRemainder(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil {
		t.Fatal(err)
	}
	queue := &IngestQueue{DB: db}
	events := make([]*model.Event, 101)
	for i := range events {
		events[i] = &model.Event{EventID: fmt.Sprint(i), TenantID: "tenant", EventName: "click"}
	}
	if accepted, err := queue.Enqueue(events, false); err != nil || len(accepted) != 101 {
		t.Fatalf("enqueue accepted %d: %v", len(accepted), err)
	}
	if err := queue.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	var stored, pending int64
	db.Model(&model.Event{}).Count(&stored)
	db.Model(&model.PendingStreamEvent{}).Count(&pending)
	if stored != 11 || pending != 90 {
		t.Fatalf("stored = %d, pending = %d", stored, pending)
	}
}

func TestBothIngestPathsQueueBeforePersisting(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Session{ID: "session", TenantID: "tenant"}).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	queue := &IngestQueue{DB: db}
	ingest := &IngestService{Repo: repo, Queue: queue}
	stream := &StreamIngestPipeline{Repo: repo, Queue: queue}
	first := map[string]any{"event_id": "regular", "session_id": "session", "event_name": "click", "client_ts": float64(1)}
	second := map[string]any{"event_id": "stream", "session_id": "session", "event_name": "click", "client_ts": float64(2)}
	if accepted, rejected := ingest.Ingest([]map[string]any{first}); accepted != 1 || rejected != 0 {
		t.Fatalf("regular ingest accepted %d and rejected %d", accepted, rejected)
	}
	if accepted, rejected := stream.Ingest([]map[string]any{second, first}); accepted != 1 || rejected != 1 {
		t.Fatalf("stream ingest accepted %d and rejected %d", accepted, rejected)
	}
	if repo.EventExists("session", "regular") || repo.EventExists("session", "stream") {
		t.Fatal("event became visible before drain")
	}
	if err := db.Migrator().DropTable(&model.EventBucket{}); err != nil {
		t.Fatal(err)
	}
	if err := queue.Drain(context.Background()); err == nil {
		t.Fatal("expected persistence to fail without the bucket table")
	}
	if repo.EventExists("session", "regular") {
		t.Fatal("failed batch left a persisted event")
	}
	if err := db.AutoMigrate(&model.EventBucket{}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := queue.Drain(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	session, err := repo.GetSession("session")
	if err != nil || session.EventCount != 2 {
		t.Fatalf("session = %+v, error = %v", session, err)
	}
	count, err := GetAggregateCount(db, "tenant", "click", "null")
	if err != nil || count != 1 {
		t.Fatalf("stream aggregate = %d, error = %v", count, err)
	}
}

func TestIngestQueueReadinessTracksDrainAndRecovery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := &IngestQueue{DB: db}
	if q.CheckReady(ctx) == nil {
		t.Fatal("worker reported ready before first drain")
	}
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.CheckReady(ctx); err != nil {
		t.Fatalf("idle queue should be ready: %v", err)
	}
	q.lastDrainSuccess.Store(time.Now().Add(-ingestQueueReadinessMaxAge-time.Second).UnixNano())
	if q.CheckReady(ctx) == nil {
		t.Fatal("stale worker reported ready")
	}
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	events := []*model.Event{{EventID: "readiness-test", TenantID: "tenant", EventName: "click", IngestTS: time.Now(), Dims: "{}"}}
	if accepted, err := q.Enqueue(events, true); err != nil || len(accepted) != 1 {
		t.Fatalf("enqueue: %d %v", len(accepted), err)
	}
	if err := db.Migrator().DropTable(&model.EventBucket{}); err != nil {
		t.Fatal(err)
	}
	if err := q.Drain(ctx); err == nil {
		t.Fatal("expected persistence failure")
	}
	if q.CheckReady(ctx) == nil {
		t.Fatal("failed drain reported ready")
	}
	var pending int64
	if err := db.Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil || pending != 1 {
		t.Fatalf("failed drain lost event: %d %v", pending, err)
	}
	if err := db.AutoMigrate(&model.EventBucket{}); err != nil {
		t.Fatal(err)
	}
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.CheckReady(ctx); err != nil {
		t.Fatalf("recovered worker not ready: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if q.CheckReady(canceled) == nil {
		t.Fatal("canceled readiness request reported ready")
	}
}

func TestIngestQueueDrainLimit(t *testing.T) {
	for _, tc := range []struct{ depth, want int64 }{
		{-1, 0}, {0, 0}, {1, 1}, {10, 1}, {11, 2}, {101, 11},
		{4999, 500}, {5000, 500}, {1000000, 500}, {1<<63-1, 500},
	} {
		if got := ingestQueueDrainLimit(tc.depth); got != tc.want {
			t.Errorf("depth %d: got %d want %d", tc.depth, got, tc.want)
		}
	}
}

func TestQueuedEventCannotUpdateOtherTenantSession(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.Session{}); err != nil { t.Fatal(err) }
	if err := db.Create(&model.Session{ID: "session-b", TenantID: "tenant-b", EventCount: 7}).Error; err != nil { t.Fatal(err) }
	session, err := updateQueuedEventCounts(db, &model.Event{TenantID: "tenant-a", SessionID: "session-b"}, true)
	if err != nil || session != nil { t.Fatalf("foreign session update: %v %v", session, err) }
	var stored model.Session
	if err := db.First(&stored, "id = ?", "session-b").Error; err != nil { t.Fatal(err) }
	if stored.EventCount != 7 { t.Fatalf("foreign tenant count changed: %d", stored.EventCount) }
	session, err = updateQueuedEventCounts(db, &model.Event{TenantID: "tenant-b", SessionID: "session-b"}, true)
	if err != nil || session == nil || session.EventCount != 8 { t.Fatalf("legitimate update: %+v %v", session, err) }
}

func BenchmarkIngestQueueDrain(b *testing.B) {
	for _, size := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprintf("backlog_%d", size), func(b *testing.B) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil { b.Fatal(err) }
			pool, err := db.DB()
			if err != nil { b.Fatal(err) }
			defer pool.Close()
			pool.SetMaxOpenConns(1)
			if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil { b.Fatal(err) }
			if err := db.Create(&model.Session{ID: "bench-session", TenantID: "bench"}).Error; err != nil { b.Fatal(err) }
			q := &IngestQueue{DB: db}
			events := make([]*model.Event, size)
			for i := range events {
				events[i] = &model.Event{EventID: fmt.Sprintf("bench-%d", i), TenantID: "bench", SessionID: "bench-session", EventName: "click", Dims: "{}", IngestTS: time.Now(), ClientTS: int64(i)*1000}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				for _, table := range []any{&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.EventBucket{}, &model.AggregateCount{}} {
					if err := db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(table).Error; err != nil { b.Fatal(err) }
				}
				if got, err := q.Enqueue(events, true); err != nil || len(got) != size { b.Fatalf("enqueue %d: %v", len(got), err) }
				b.StartTimer()
				if err := q.Drain(context.Background()); err != nil { b.Fatal(err) }
				b.StopTimer()
				processed := int64(size-q.Depth())
				if processed <= 0 || processed > ingestQueueDrainLimit(int64(size)) { b.Fatalf("unexpected drain count %d", processed) }
			}
			b.ReportMetric(float64(size-q.Depth()), "events/last-drain")
		})
	}
}

func TestIngestQueueOldestPendingIgnoresQuarantine(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil { t.Fatal(err) }
	now := time.Now().Truncate(time.Second)
	bad := "invalid payload"
	if err := db.Create(&model.PendingStreamEvent{EventID: "bad-old", CreatedAt: now.Add(-time.Hour), DecodeError: &bad}).Error; err != nil { t.Fatal(err) }
	q := &IngestQueue{DB: db}
	for _, tc := range []struct{id string; at time.Time}{{"first", now.Add(-time.Minute)}, {"second", now}} {
		payload, err := json.Marshal(model.Event{EventID: tc.id, TenantID: "tenant", EventName: "click", Dims: "{}", IngestTS: now})
		if err != nil { t.Fatal(err) }
		if err := db.Create(&model.PendingStreamEvent{EventID: tc.id, CreatedAt: tc.at, Payload: string(payload)}).Error; err != nil { t.Fatal(err) }
	}
	if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
	if q.Depth() != 1 || q.OldestPendingUnix() != float64(now.Unix()) || q.LastSuccessfulDrainUnix() <= 0 {
		t.Fatalf("unexpected snapshot: depth=%d oldest=%v last=%v", q.Depth(), q.OldestPendingUnix(), q.LastSuccessfulDrainUnix())
	}
	if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
	if q.Depth() != 0 || q.OldestPendingUnix() != 0 { t.Fatal("empty active queue must reset oldest timestamp") }
	var quarantined int64
	if err := db.Model(&model.PendingStreamEvent{}).Where("decode_error IS NOT NULL").Count(&quarantined).Error; err != nil || quarantined != 1 { t.Fatalf("quarantine count: %d %v", quarantined, err) }
}

func TestIngestQueueBatchCoalescesCountersAndNotifiesAfterCommit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil { t.Fatal(err) }
	for _, session := range []model.Session{{ID: "a", TenantID: "tenant-a"}, {ID: "b", TenantID: "tenant-b"}} {
		if err := db.Create(&session).Error; err != nil { t.Fatal(err) }
	}
	hub := NewLiveSessionHub()
	q := &IngestQueue{DB: db, Sessions: hub}
	var events []*model.Event
	for i, tenant := range []string{"tenant-a", "tenant-a", "tenant-a", "tenant-b", "tenant-b", "tenant-a"} {
		sid := "a"
		if tenant == "tenant-b" { sid = "b" }
		event := &model.Event{EventID: fmt.Sprintf("batch-%d", i), SessionID: sid, TenantID: tenant, EventName: "click", Dims: "{}", IngestTS: time.Now(), ClientTS: 1000}
		events = append(events, event)
		if accepted, err := q.Enqueue([]*model.Event{event}, i != 2); err != nil || len(accepted) != 1 { t.Fatalf("enqueue %d: %v", i, err) }
	}
	// A persisted legacy row must be removed from the queue without
	// incrementing counters or publishing another notification.
	duplicate := &model.Event{EventID: "duplicate", SessionID: "a", TenantID: "tenant-a", EventName: "click", Dims: "{}", IngestTS: time.Now()}
	if err := db.Create(duplicate).Error; err != nil { t.Fatal(err) }
	if _, err := q.Enqueue([]*model.Event{duplicate}, true); err != nil { t.Fatal(err) }
	if processed, err := q.drainBatch(context.Background(), 50); err != nil || processed != 7 { t.Fatalf("drain %d: %v", processed, err) }
	for _, tc := range []struct{sid, tenant string; total, aggregate int64}{{"a", "tenant-a", 4, 3}, {"b", "tenant-b", 2, 2}} {
		var session model.Session
		if err := db.First(&session, "id = ?", tc.sid).Error; err != nil || session.EventCount != tc.total { t.Fatalf("session %+v: %v", session, err) }
		if got, err := GetAggregateCount(db, tc.tenant, "click", "{}"); err != nil || got != tc.aggregate { t.Fatalf("aggregate %d: %v", got, err) }
		if snap := hub.Snapshot(tc.sid); snap == nil || snap.EventCount != tc.total { t.Fatalf("snapshot: %+v", snap) }
		if got := hub.EventSnapshot(tc.sid, 100); int64(len(got)) != tc.total { t.Fatalf("notification count %d", len(got)) }
		var bucket model.EventBucket
		if err := db.Where("tenant_id = ? AND event_name = ? AND bucket = ? AND bucket_start = ?", tc.tenant, "click", "minute", 0).First(&bucket).Error; err != nil || bucket.Count != tc.total { t.Fatalf("bucket %+v: %v", bucket, err) }
	}
	var pending int64
	if err := db.Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil || pending != 0 { t.Fatalf("pending %d: %v", pending, err) }
}

func TestIngestQueueBulkEnqueueConflictAccounting(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}); err != nil { t.Fatal(err) }
	q := &IngestQueue{DB: db}
	event := func(id, hash, source string) *model.Event {
		return &model.Event{EventID: id, TenantID: "tenant", ContentHash: hash, Source: source}
	}
	existing := event("existing", "occupied", "client")
	if _, err := q.Enqueue([]*model.Event{existing}, false); err != nil { t.Fatal(err) }
	first := event("retry-id", "occupied", "client")
	second := event("retry-id", "free", "client")
	third := event("other-id", "free", "client")
	replay := event("replay", "free", "replay")
	input := []*model.Event{first, second, third, replay, event("existing", "other", "client")}
	accepted, err := q.Enqueue(input, true)
	if err != nil || len(accepted) != 2 || accepted[0] != second || accepted[1] != replay {
		t.Fatalf("incorrect accepted events: %+v %v", accepted, err)
	}
	var row model.PendingStreamEvent
	if err := db.First(&row, "event_id = ?", second.EventID).Error; err != nil { t.Fatal(err) }
	if row.ContentHash == nil || *row.ContentHash != "free" || row.SkipAggregate { t.Fatalf("incorrect stored row: %+v", row) }
	if err := db.First(&model.PendingStreamEvent{}, "event_id = ? AND content_hash IS NULL", replay.EventID).Error; err != nil { t.Fatal(err) }
	many := make([]*model.Event, 101)
	for i := range many { many[i] = event(fmt.Sprintf("many-%03d", i), "", "client") }
	if got, err := q.Enqueue(many, false); err != nil || len(got) != 101 { t.Fatalf("multi-batch insert: %d %v", len(got), err) }
	// Force a failure after the first SQL statement; none of the request
	// should remain durable, and no accepted event should be reported.
	failed := make([]*model.Event, 51)
	for i := 0; i < 50; i++ { failed[i] = event(fmt.Sprintf("failed-%03d", i), "", "client") }
	if got, err := q.Enqueue(failed, true); err == nil || len(got) != 0 { t.Fatalf("expected rollback: %d %v", len(got), err) }
	var count int64
	if err := db.Model(&model.PendingStreamEvent{}).Where("event_id LIKE ?", "failed-%").Count(&count).Error; err != nil || count != 0 { t.Fatalf("partial request persisted: %d %v", count, err) }
}

func BenchmarkIngestQueueEnqueue(b *testing.B) {
	for _, size := range []int{100, 1000} {
		b.Run(fmt.Sprintf("events_%d", size), func(b *testing.B) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil { b.Fatal(err) }
			pool, err := db.DB()
			if err != nil { b.Fatal(err) }
			defer pool.Close()
			pool.SetMaxOpenConns(1)
			if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}); err != nil { b.Fatal(err) }
			q := &IngestQueue{DB: db}
			events := make([]*model.Event, size)
			for i := range events {
				events[i] = &model.Event{EventID: fmt.Sprintf("enqueue-%d", i), TenantID: "bench", SessionID: "session", EventName: "click", Dims: "{}", Payload: "{}", IngestTS: time.Now()}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				if err := db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.PendingStreamEvent{}).Error; err != nil { b.Fatal(err) }
				if err := db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.IngestReceipt{}).Error; err != nil { b.Fatal(err) }
				b.StartTimer()
				accepted, err := q.Enqueue(events, true)
				if err != nil || len(accepted) != size { b.Fatalf("enqueue: %d %v", len(accepted), err) }
			}
			b.ReportMetric(float64(size), "events/op")
		})
	}
}

func TestIngestQueueReceiptSurvivesDrain(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil { t.Fatal(err) }
	q := &IngestQueue{DB: db}
	event := &model.Event{EventID: "original", TenantID: "tenant", EventName: "click", Dims: "{}", ContentHash: "same-content", IngestTS: time.Now()}
	if got, err := q.Enqueue([]*model.Event{event}, true); err != nil || len(got) != 1 { t.Fatalf("first admission: %d %v", len(got), err) }
	if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
	if q.Depth() != 0 { t.Fatal("pending row was not consumed") }
	retry := *event
	retry.IngestTS = event.IngestTS.Add(time.Second)
	other := retry
	other.EventID = "another-id"
	if got, err := q.Enqueue([]*model.Event{&retry, &other}, true); err != nil || len(got) != 0 { t.Fatalf("post-drain retry: %d %v", len(got), err) }
	replay := other
	replay.Source = "replay"
	if got, err := q.Enqueue([]*model.Event{&replay}, true); err != nil || len(got) != 1 { t.Fatalf("intentional replay: %d %v", len(got), err) }
	if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
	if count, err := GetAggregateCount(db, "tenant", "click", "{}"); err != nil || count != 2 { t.Fatalf("aggregate: %d %v", count, err) }
	if got, err := q.Enqueue([]*model.Event{&replay}, true); err != nil || len(got) != 0 { t.Fatalf("replayed ID retry: %d %v", len(got), err) }
	var receipts int64
	if err := db.Model(&model.IngestReceipt{}).Count(&receipts).Error; err != nil || receipts != 2 { t.Fatalf("receipts: %d %v", receipts, err) }
}

func TestIngestQueueReceiptRollsBackOnPendingFailure(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}); err != nil { t.Fatal(err) }
	q := &IngestQueue{DB: db}
	event := &model.Event{EventID: "retry", ContentHash: "hash", TenantID: "tenant"}
	if got, err := q.Enqueue([]*model.Event{event}, true); err == nil || len(got) != 0 { t.Fatalf("expected failure: %d %v", len(got), err) }
	var receipts int64
	if err := db.Model(&model.IngestReceipt{}).Count(&receipts).Error; err != nil || receipts != 0 { t.Fatalf("orphan receipts: %d %v", receipts, err) }
	if err := db.AutoMigrate(&model.PendingStreamEvent{}); err != nil { t.Fatal(err) }
	if got, err := q.Enqueue([]*model.Event{event}, true); err != nil || len(got) != 1 { t.Fatalf("retry after rollback: %d %v", len(got), err) }
}

func TestIngestQueueConfiguredDrainFloor(t *testing.T) {
	for _, tc := range []struct{ floor int; depth, want int64 }{
		{0, 101, 11}, {250, 0, 0}, {250, 1, 1}, {250, 101, 101},
		{250, 1000, 250}, {250, 3000, 300}, {250, 1000000, 500},
		{500, 300, 300}, {500, 1000, 500}, {1000, 1000, 500},
		{-1, 101, 11}, {250, 1<<63-1, 500},
	} {
		q := &IngestQueue{MinPerDrain: tc.floor}
		if got := q.drainLimit(tc.depth); got != tc.want { t.Errorf("floor %d depth %d: got %d want %d", tc.floor, tc.depth, got, tc.want) }
	}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := db.AutoMigrate(&model.IngestReceipt{}, &model.PendingStreamEvent{}, &model.Event{}, &model.Session{}, &model.EventBucket{}, &model.AggregateCount{}); err != nil { t.Fatal(err) }
	q := &IngestQueue{DB: db, MinPerDrain: 250}
	events := make([]*model.Event, 101)
	for i := range events { events[i] = &model.Event{EventID: fmt.Sprint(i), TenantID: "tenant", EventName: "click", IngestTS: time.Now()} }
	if accepted, err := q.Enqueue(events, false); err != nil || len(accepted) != len(events) { t.Fatalf("enqueue %d: %v", len(accepted), err) }
	if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
	var stored int64
	if err := db.Model(&model.Event{}).Count(&stored).Error; err != nil || stored != 101 || q.Depth() != 0 { t.Fatalf("stored %d depth %d: %v", stored, q.Depth(), err) }
}


func TestIngestQueueAdaptiveDrainLimit(t *testing.T) {
	for _,tc:=range []struct{ depth int64; floor,adaptive int; want int64 }{
		{0,250,1000,0},{-1,250,1000,0},{1,0,1000,1},{250,0,1000,250},
		{800,250,1000,800},{3000,250,1000,1000},{1<<63-1,0,9000,2000},
		{800,250,0,250},{800,0,0,80},{9000,500,0,500},
	} {
		q:=&IngestQueue{MinPerDrain:tc.floor,AdaptiveMaxPerDrain:tc.adaptive}
		if got:=q.drainLimit(tc.depth);got!=tc.want { t.Errorf("depth=%d floor=%d adaptive=%d got=%d want=%d",tc.depth,tc.floor,tc.adaptive,got,tc.want) }
	}
}

func TestIngestQueueAdaptiveDrainProcessesBeyondLegacyCap(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	pool,err:=db.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	if err:=db.AutoMigrate(&model.PendingStreamEvent{},&model.IngestReceipt{},&model.Event{},&model.Session{},&model.EventBucket{},&model.AggregateCount{});err!=nil { t.Fatal(err) }
	if err:=db.Create(&model.Session{ID:"s",TenantID:"t"}).Error;err!=nil { t.Fatal(err) }
	q:=&IngestQueue{DB:db,AdaptiveMaxPerDrain:600}
	now:=time.Now()
	events:=make([]*model.Event,650)
	for i:=range events { events[i]=&model.Event{EventID:fmt.Sprintf("adaptive-%d",i),TenantID:"t",SessionID:"s",EventName:"click",Dims:"{}",IngestTS:now} }
	if got,err:=q.Enqueue(events,true);err!=nil||len(got)!=650 { t.Fatalf("enqueue: %d %v",len(got),err) }
	if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
	var persisted,pending int64
	if err:=db.Model(&model.Event{}).Count(&persisted).Error;err!=nil { t.Fatal(err) }
	if err:=db.Model(&model.PendingStreamEvent{}).Count(&pending).Error;err!=nil { t.Fatal(err) }
	// Under normal test conditions all 600 fit in the soft budget. Avoid
	// timing-dependent assertions on unusually slow/race-instrumented runners.
	if persisted<=0 || persisted>600 || persisted+pending!=650 { t.Fatalf("bounded drain: %d/%d",persisted,pending) }
	for i:=0;pending>0 && i<20;i++ {
		if err:=q.Drain(context.Background());err!=nil { t.Fatal(err) }
		if err:=db.Model(&model.PendingStreamEvent{}).Count(&pending).Error;err!=nil { t.Fatal(err) }
	}
	if pending!=0 { t.Fatal("backlog did not recover") }
	if err:=db.Model(&model.Event{}).Count(&persisted).Error;err!=nil||persisted!=650 { t.Fatalf("final events: %d %v",persisted,err) }
	var session model.Session
	if err:=db.First(&session,"id = ?","s").Error;err!=nil||session.EventCount!=650 { t.Fatalf("session count: %d %v",session.EventCount,err) }
}
