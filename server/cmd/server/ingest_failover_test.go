package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Only run on the disposable PostgreSQL integration database. The test
// terminates exactly the backend identified inside its own drain transaction.
func TestPostgresIngestWorkerConnectionLoss(t *testing.T) {
	ownerURL, runtimeURL, ingestURL := os.Getenv("DATABASE_URL"), os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL")
	if ownerURL == "" || runtimeURL == "" || ingestURL == "" || os.Getenv("EYE_TEST_MATERIALIZED_QUOTA") != "1" {
		t.Skip("disposable PostgreSQL materialized quota fixture required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := &config.Config{DBDriver: "postgres", DBMigrationMode: "external", EnablePostgresRLS: true, DatabaseURL: runtimeURL, IngestDatabaseURL: ingestURL}
	runtime, err := storage.OpenDatabase(cfg)
	if err != nil { t.Fatal(err) }
	runtimePool, err := runtime.DB()
	if err != nil { t.Fatal(err) }
	defer runtimePool.Close()
	ownerCfg := *cfg
	ownerCfg.DatabaseURL = ownerURL
	owner, err := storage.OpenDatabase(&ownerCfg)
	if err != nil { t.Fatal(err) }
	ownerPool, err := owner.DB()
	if err != nil { t.Fatal(err) }
	defer ownerPool.Close()

	firstDB, closeFirst, err := openIngestDatabase(ctx, runtime, cfg)
	if err != nil { t.Fatal(err) }
	defer closeFirst()
	secondDB, closeSecond, err := openIngestDatabase(ctx, runtime, cfg)
	if err != nil { t.Fatal(err) }
	defer closeSecond()
	if err := verifySharedDatabase(ctx, owner, firstDB); err != nil { t.Fatal(err) }
	if err := storage.ValidateMaterializedQuotaUsage(secondDB); err != nil { t.Fatal(err) }

	var existingPending int64
	if err := runtime.WithContext(ctx).Model(&model.PendingStreamEvent{}).Count(&existingPending).Error; err != nil || existingPending != 0 {
		t.Fatalf("connection-loss test requires an empty disposable queue: %d %v", existingPending, err)
	}

	const total = 50
	id := uuid.NewString()
	now := time.Now().UTC()
	defer func() {
		for _, table := range []any{&model.PendingStreamEvent{}, &model.IngestReceipt{}} {
			if err := runtime.Where("event_id LIKE ?", id+"-%").Delete(table).Error; err != nil { t.Errorf("cleanup: %v", err) }
		}
		for _, table := range []any{&model.Event{}, &model.EventBucket{}, &model.AggregateCount{}, &model.Session{}} {
			if err := runtime.Where("tenant_id = ?", id).Delete(table).Error; err != nil { t.Errorf("cleanup: %v", err) }
		}
		if err := runtime.Where("id = ?", id).Delete(&model.Tenant{}).Error; err != nil { t.Errorf("cleanup tenant: %v", err) }
	}()
	if err := runtime.Create(&model.Tenant{ID: id, Name: id, MonthlyEventLimit: total+4, MonthlyStorageLimit: (total+4)*4}).Error; err != nil { t.Fatal(err) }
	if err := runtime.Create(&model.Session{ID: id, TenantID: id}).Error; err != nil { t.Fatal(err) }
	events := make([]*model.Event, total)
	for i := range events {
		eventID := fmt.Sprintf("%s-%d", id, i)
		events[i] = &model.Event{EventID: eventID, ContentHash: eventID, TenantID: id, SessionID: id, EventName: "click", Dims: "{}", Payload: "{}", IngestTS: now, ClientTS: now.UnixMilli()}
	}
	newQueue := func(db *gorm.DB) *service.IngestQueue {
		return &service.IngestQueue{DB: db, SetTenantContext: storage.SetTenantContext, MinPerDrain: total, EnforceQuotas: true, MaterializedQuotaUsage: true}
	}
	first, second := newQueue(firstDB), newQueue(secondDB)
	// Establish readiness before injecting a fault, so the subsequent failure
	// assertion cannot pass merely because this worker has never drained.
	if err := first.Drain(ctx); err != nil { t.Fatal(err) }
	if err := first.CheckReady(ctx); err != nil { t.Fatalf("initial worker readiness: %v", err) }
	if got, err := first.EnqueueForSessions(events, true); err != nil || len(got) != total { t.Fatalf("seed admission: %d %v", len(got), err) }

	// The after-delete callback runs on the same SQL transaction, after
	// events, all derived state, and the pending-row deletion have executed.
	// An external observer must still see only the previously committed queue.
	pidCh := make(chan int, 1)
	release := make(chan struct{})
	if err := firstDB.Callback().Delete().After("gorm:delete").Before("gorm:commit_or_rollback_transaction").Register("eye:test_interrupt_drain", func(tx *gorm.DB) {
		if tx.Error != nil || tx.Statement.Table != "pending_stream_events" { return }
		var pid int
		if err := tx.Session(&gorm.Session{NewDB: true}).Raw("SELECT pg_backend_pid()").Row().Scan(&pid); err != nil { tx.AddError(err); return }
		select {
		case pidCh <- pid:
		case <-ctx.Done(): tx.AddError(ctx.Err()); return
		}
		select {
		case <-release:
		case <-ctx.Done(): tx.AddError(ctx.Err())
		}
	}); err != nil { t.Fatal(err) }

	drainResult := make(chan error, 1)
	finished := make(chan struct{})
	go func() { defer close(finished); drainResult <- first.Drain(ctx) }()
	defer func() { cancel(); <-finished }()

	var pid int
	select {
	case pid = <-pidCh:
	case err := <-drainResult: t.Fatalf("drain exited before interruption point: %v", err)
	case <-ctx.Done(): t.Fatal(ctx.Err())
	}

	verify := func(wantRaw, wantPending int64) {
		t.Helper()
		db := runtime.WithContext(ctx)
		for _, c := range []struct{ table any; filter string; value string; want int64 }{
			{&model.Event{}, "tenant_id = ?", id, wantRaw},
			{&model.PendingStreamEvent{}, "event_id LIKE ?", id+"-%", wantPending},
			{&model.IngestReceipt{}, "tenant_id = ?", id, wantRaw+wantPending},
		} {
			var got int64
			if err := db.Model(c.table).Where(c.filter, c.value).Count(&got).Error; err != nil || got != c.want { t.Fatalf("%T count: %d want %d: %v", c.table, got, c.want, err) }
		}
		var session model.Session
		if err := db.First(&session, "id = ?", id).Error; err != nil || session.EventCount != wantRaw { t.Fatalf("session count: %d want %d: %v", session.EventCount, wantRaw, err) }
		for _, table := range []any{&model.AggregateCount{}, &model.EventBucket{}} {
			var got int64
			query := db.Model(table).Where("tenant_id = ?", id)
			if _, ok := table.(*model.EventBucket); ok { query = query.Where("bucket = ?", "minute") }
			if err := query.Select("COALESCE(SUM(count),0)").Scan(&got).Error; err != nil || got != wantRaw { t.Fatalf("%T sum: %d want %d: %v", table, got, wantRaw, err) }
		}
		var usage struct { EventCount, StorageBytes int64 }
		if err := db.Raw("SELECT COALESCE(SUM(event_count),0) AS event_count, COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?", id).Scan(&usage).Error; err != nil || usage.EventCount != wantRaw || usage.StorageBytes != wantRaw*4 { t.Fatalf("usage summary: %+v want %d/%d: %v", usage, wantRaw, wantRaw*4, err) }
	}

	verify(0, total)
	// SKIP LOCKED means the survivor must not process the paused batch.
	if err := second.Drain(ctx); err != nil { t.Fatalf("survivor while rows locked: %v", err) }
	verify(0, total)
	var terminated bool
	if err := owner.WithContext(ctx).Raw("SELECT pg_terminate_backend(?, 5000)", pid).Scan(&terminated).Error; err != nil || !terminated { t.Fatalf("terminate test backend %d: %v %v", pid, terminated, err) }
	close(release)
	select {
	case err := <-drainResult: if err == nil { t.Fatal("interrupted drain unexpectedly succeeded") }
	case <-ctx.Done(): t.Fatal(ctx.Err())
	}
	if err := first.CheckReady(ctx); err == nil { t.Fatal("failed worker still ready") }
	verify(0, total)

	// Leave unused quota slots so duplicates are rejected by receipts,
	// not merely by an exhausted quota. Repeat before and after recovery.
	if got, err := second.EnqueueForSessions(events, true); err != nil || len(got) != 0 { t.Fatalf("retry before recovery: %d %v", len(got), err) }
	if err := second.Drain(ctx); err != nil { t.Fatalf("survivor recovery: %v", err) }
	if err := second.CheckReady(ctx); err != nil { t.Fatal(err) }
	verify(total, 0)
	if got, err := second.EnqueueForSessions(events, true); err != nil || len(got) != 0 { t.Fatalf("retry after recovery: %d %v", len(got), err) }
	verify(total, 0)
	// The failed worker must rejoin using its original pool, without a
	// process restart or a replacement IngestQueue. Remove only the test hook.
	if err := firstDB.Callback().Delete().Remove("eye:test_interrupt_drain"); err != nil { t.Fatal(err) }
	fresh := *events[0]
	fresh.EventID = id + "-rejoin"
	fresh.ContentHash = fresh.EventID
	if got, err := second.EnqueueForSessions([]*model.Event{&fresh}, true); err != nil || len(got) != 1 { t.Fatalf("fresh admission: %d %v", len(got), err) }
	verify(total, 1)
	if err := first.Drain(ctx); err != nil { t.Fatalf("rejoining worker drain: %v", err) }
	if err := first.CheckReady(ctx); err != nil { t.Fatalf("rejoining worker readiness: %v", err) }
	verify(total+1, 0)
	if err := second.Drain(ctx); err != nil { t.Fatalf("survivor after rejoin: %v", err) }
	verify(total+1, 0)
	t.Logf("INGEST_FAILOVER interrupted_backend=%d recovered_events=%d rejoined_events=1 receipts=%d pending=0 duplicate_admissions=0", pid, total, total+1)

	// Simulate a lost COMMIT acknowledgement at the transaction boundary:
	// PostgreSQL commits successfully, but GORM receives an error. This is
	// deterministic and does not pretend to exercise a real network proxy.
	pool, err := firstDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	fault := &lostCommitAckPool{DB: pool}
	faultDB := firstDB.Session(&gorm.Session{Context: ctx, NewDB: true})
	faultDB.Statement.ConnPool = fault
	uncertain := newQueue(faultDB)
	if err := uncertain.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := uncertain.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}

	ambiguous := fresh
	ambiguous.EventID = id + "-ambiguous"
	ambiguous.ContentHash = ambiguous.EventID
	fault.armed = true
	got, err := uncertain.EnqueueForSessions([]*model.Event{&ambiguous}, true)
	if !errors.Is(err, errLostCommitAck) || len(got) != 0 || fault.armed {
		t.Fatalf("ambiguous admission: accepted=%d armed=%t err=%v", len(got), fault.armed, err)
	}
	verify(total+1, 1)
	// There is still quota headroom; deduplication must be due to the
	// committed receipt, not a quota rejection.
	if got, err := second.EnqueueForSessions([]*model.Event{&ambiguous}, true); err != nil || len(got) != 0 {
		t.Fatalf("ambiguous admission retry: %d %v", len(got), err)
	}
	verify(total+1, 1)

	fault.armed = true
	if err := uncertain.Drain(ctx); !errors.Is(err, errLostCommitAck) || fault.armed {
		t.Fatalf("ambiguous drain: armed=%t err=%v", fault.armed, err)
	}
	if err := uncertain.CheckReady(ctx); err == nil {
		t.Fatal("worker remained ready after ambiguous drain")
	}
	// The drain actually committed. Another worker must not reapply any
	// writes, even though the original worker reported an error.
	verify(total+2, 0)
	if err := second.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := second.EnqueueForSessions([]*model.Event{&ambiguous}, true); err != nil || len(got) != 0 {
		t.Fatalf("ambiguous drain retry: %d %v", len(got), err)
	}
	verify(total+2, 0)
	if err := uncertain.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := uncertain.CheckReady(ctx); err != nil {
		t.Fatalf("readiness after ambiguous drain: %v", err)
	}
	verify(total+2, 0)
	t.Log("INGEST_AMBIGUOUS_COMMIT admission_committed=true drain_committed=true duplicate_admissions=0 pending=0")
}

var errLostCommitAck = errors.New("test: commit succeeded but acknowledgement was lost")

// Only used synchronously by the fault-injection test. The embedded pool
// retains normal query behaviour; BeginTx wraps just the transaction.
type lostCommitAckPool struct {
	*sql.DB
	armed bool
}

func (p *lostCommitAckPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	tx, err := p.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &lostCommitAckTx{Tx: tx, pool: p}, nil
}

type lostCommitAckTx struct {
	*sql.Tx
	pool *lostCommitAckPool
}

func (tx *lostCommitAckTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	if tx.pool.armed {
		tx.pool.armed = false
		return errLostCommitAck
	}
	return nil
}

var _ gorm.ConnPoolBeginner = (*lostCommitAckPool)(nil)
var _ gorm.TxCommitter = (*lostCommitAckTx)(nil)

