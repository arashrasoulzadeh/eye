package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"regexp"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func restartTestWorker(t *testing.T, ctx context.Context) (*gorm.DB, *service.IngestQueue) {
	t.Helper()
	cfg := &config.Config{
		DBDriver: "postgres", DBMigrationMode: "external", EnablePostgresRLS: true,
		DatabaseURL: os.Getenv("RUNTIME_DATABASE_URL"), IngestDatabaseURL: os.Getenv("INGEST_DATABASE_URL"),
	}
	runtime, err := storage.OpenDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := runtime.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	db, closeDB, err := openIngestDatabase(ctx, runtime, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	if err := storage.ValidateMaterializedQuotaUsage(db); err != nil {
		t.Fatal(err)
	}
	return runtime, &service.IngestQueue{
		DB: db, SetTenantContext: storage.SetTenantContext, MinPerDrain: 50,
		EnforceQuotas: true, MaterializedQuotaUsage: true,
	}
}

// This subprocess has its own connection pools and queue instance. It
// performs no Docker actions and is never selected by ordinary test runs.
func TestPostgresRestartDrainChild(t *testing.T) {
	if os.Getenv("EYE_TEST_RESTART_CHILD") != "1" || os.Getenv("GITHUB_ACTIONS") != "true" ||
		os.Getenv("EYE_TEST_MATERIALIZED_QUOTA") != "1" || os.Getenv("RUNTIME_DATABASE_URL") == "" ||
		os.Getenv("INGEST_DATABASE_URL") == "" {
		t.Skip("CI restart subprocess only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, worker := restartTestWorker(t, ctx)
	// Optional crash mode: notify the parent only after all drain writes
	// and pending deletion have executed inside the still-open transaction.
	if marker := os.Getenv("EYE_TEST_DRAIN_CRASH_MARKER"); marker != "" {
		if err := worker.DB.Callback().Delete().After("gorm:delete").Before("gorm:commit_or_rollback_transaction").Register("eye:test_process_crash", func(tx *gorm.DB) {
			if tx.Error != nil || tx.Statement.Table != "pending_stream_events" {
				return
			}
			if err := os.WriteFile(marker, []byte("uncommitted"), 0600); err != nil {
				tx.AddError(err)
				return
			}
			// If the parent fails to kill us, roll back rather than commit.
			<-ctx.Done()
			tx.AddError(ctx.Err())
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("INGEST_RESTART_CHILD drained=true ready=true")
}

// Only the disposable PostgreSQL service container of this Actions job may
// be stopped. This checks a restart of the same durable data directory,
// not a primary promotion or recovery from a lost disk.
func TestPostgresIngestDatabaseRestart(t *testing.T) {
	container := os.Getenv("EYE_TEST_POSTGRES_RESTART_CONTAINER")
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("EYE_TEST_MATERIALIZED_QUOTA") != "1" || container == "" {
		t.Skip("disposable GitHub Actions service container required")
	}
	if !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(container) ||
		os.Getenv("RUNTIME_DATABASE_URL") == "" || os.Getenv("INGEST_DATABASE_URL") == "" {
		t.Fatal("restart fixture requires exact container ID and scoped database URLs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	runtime, worker := restartTestWorker(t, ctx)
	pool, err := runtime.DB()
	if err != nil {
		t.Fatal(err)
	}
	var pending int64
	if err := runtime.WithContext(ctx).Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil || pending != 0 {
		t.Fatalf("restart test requires empty disposable queue: %d %v", pending, err)
	}

	id := uuid.NewString()
	now := time.Now().UTC()
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		db := runtime.WithContext(cleanupCtx)
		for _, table := range []any{&model.PendingStreamEvent{}, &model.IngestReceipt{}} {
			if err := db.Where("event_id LIKE ?", id+"-%").Delete(table).Error; err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
		for _, table := range []any{&model.Event{}, &model.EventBucket{}, &model.AggregateCount{}, &model.Session{}} {
			if err := db.Where("tenant_id = ?", id).Delete(table).Error; err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
		if err := db.Where("id = ?", id).Delete(&model.Tenant{}).Error; err != nil {
			t.Errorf("cleanup tenant: %v", err)
		}
	}()
	db := runtime.WithContext(ctx)
	if err := db.Create(&model.Tenant{ID: id, Name: id, MonthlyEventLimit: 7, MonthlyStorageLimit: 28}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Session{ID: id, TenantID: id}).Error; err != nil {
		t.Fatal(err)
	}
	events := make([]*model.Event, 6)
	for i := range events {
		key := fmt.Sprintf("%s-%d", id, i)
		events[i] = &model.Event{EventID: key, ContentHash: key, TenantID: id, SessionID: id,
			EventName: "click", Dims: "{}", Payload: "{}", IngestTS: now, ClientTS: now.UnixMilli()}
	}
	admit := func(batch []*model.Event, want int) {
		t.Helper()
		got, err := worker.EnqueueForSessions(batch, true)
		if err != nil || len(got) != want {
			t.Fatalf("admission: got %d want %d: %v", len(got), want, err)
		}
	}
	verify := func(raw, queued int64) {
		t.Helper()
		for _, c := range []struct {
			table any
			filter string
			value string
			want int64
		}{
			{&model.Event{}, "tenant_id = ?", id, raw},
			{&model.PendingStreamEvent{}, "event_id LIKE ?", id+"-%", queued},
			{&model.IngestReceipt{}, "tenant_id = ?", id, raw+queued},
		} {
			var got int64
			if err := db.Model(c.table).Where(c.filter, c.value).Count(&got).Error; err != nil || got != c.want {
				t.Fatalf("%T count: got %d want %d: %v", c.table, got, c.want, err)
			}
		}
		var session model.Session
		if err := db.First(&session, "id = ?", id).Error; err != nil || session.EventCount != raw {
			t.Fatalf("session count: %d want %d: %v", session.EventCount, raw, err)
		}
		for _, table := range []any{&model.AggregateCount{}, &model.EventBucket{}} {
			q := db.Model(table).Where("tenant_id = ?", id)
			if _, ok := table.(*model.EventBucket); ok {
				q = q.Where("bucket = ?", "minute")
			}
			var got int64
			if err := q.Select("COALESCE(SUM(count),0)").Scan(&got).Error; err != nil || got != raw {
				t.Fatalf("%T sum: %d want %d: %v", table, got, raw, err)
			}
		}
		var usage struct { EventCount, StorageBytes int64 }
		if err := db.Raw("SELECT COALESCE(SUM(event_count),0) AS event_count, COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?", id).Scan(&usage).Error; err != nil || usage.EventCount != raw || usage.StorageBytes != 4*raw {
			t.Fatalf("quota summary: %+v want %d/%d: %v", usage, raw, 4*raw, err)
		}
	}

	admit(events[:1], 1)
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	admit(events[1:3], 2)
	verify(1, 2)

	docker := func(c context.Context, args ...string) error {
		out, err := exec.CommandContext(c, "docker", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("docker %s: %w: %s", args[0], err, out)
		}
		return nil
	}
	stopped := true
	// Restore the disposable service even if an outage assertion fails.
	defer func() {
		if stopped {
			c, stop := context.WithTimeout(context.Background(), 30*time.Second)
			defer stop()
			if err := docker(c, "start", container); err != nil {
				t.Error(err)
			}
		}
	}()
	if err := docker(ctx, "stop", "--time", "10", container); err != nil {
		t.Fatal(err)
	}
	outageCtx, stopOutage := context.WithTimeout(ctx, 5*time.Second)
	err = worker.Drain(outageCtx)
	stopOutage()
	if err == nil {
		t.Fatal("drain succeeded with database stopped")
	}
	if err := worker.CheckReady(ctx); err == nil {
		t.Fatal("worker remained ready after failed drain")
	}
	if err := docker(ctx, "start", container); err != nil {
		t.Fatal(err)
	}
	for {
		pingCtx, stopPing := context.WithTimeout(ctx, time.Second)
		err := pool.PingContext(pingCtx)
		stopPing()
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("database did not return after restart: %v", err)
		case <-time.After(250*time.Millisecond):
		}
	}
	stopped = false
	verify(1, 2)
	// Receipts must reject retries while there is still quota headroom.
	admit(events[:3], 0)
	verify(1, 2)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, exe, "-test.run=^TestPostgresRestartDrainChild$", "-test.v", "-test.count=1", "-test.timeout=25s")
	child.Env = append(os.Environ(), "EYE_TEST_RESTART_CHILD=1")
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("separate drain process: %v\n%s", err, out)
	}
	if !regexp.MustCompile("INGEST_RESTART_CHILD drained=true ready=true").Match(out) {
		t.Fatalf("child did not exercise the drain: %s", out)
	}
	verify(3, 0)
	admit(events[:3], 0)
	// The original worker and its existing pool can also rejoin.
	admit(events[3:4], 1)
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	verify(4, 0)
	t.Log("INGEST_DATABASE_RESTART persisted_before=1 recovered_pending=2 rejoined_events=1 pending=0 duplicate_admissions=0")

	// Crash a separate worker while its drain transaction is open.
	// Kill only the exact subprocess launched by this test, never a
	// production server or a process located by name.
	admit(events[4:], 2)
	verify(4, 2)
	marker := filepath.Join(t.TempDir(), "drain-paused")
	crashCtx, stopCrash := context.WithTimeout(ctx, 15*time.Second)
	defer stopCrash()
	crashing := exec.CommandContext(crashCtx, exe, "-test.run=^TestPostgresRestartDrainChild$", "-test.v", "-test.count=1", "-test.timeout=25s")
	crashing.Env = append(os.Environ(), "EYE_TEST_RESTART_CHILD=1", "EYE_TEST_DRAIN_CRASH_MARKER="+marker)
	if err := crashing.Start(); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- crashing.Wait(); close(result) }()
	defer func() {
		_ = crashing.Process.Kill()
		<-result
	}()
	for {
		data, err := os.ReadFile(marker)
		if err == nil && string(data) == "uncommitted" {
			break
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case err := <-result:
			t.Fatalf("child exited before crash point: %v", err)
		case <-crashCtx.Done():
			t.Fatal("child did not reach the uncommitted drain")
		case <-time.After(25*time.Millisecond):
		}
	}
	verify(4, 2)
	if err := worker.Drain(crashCtx); err != nil {
		t.Fatal(err)
	}
	verify(4, 2) // survivor skipped rows locked by the child
	if err := crashing.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("expected killed process, got %v", err)
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
			t.Fatalf("unexpected child exit: %v", err)
		}
	case <-crashCtx.Done():
		t.Fatal("child did not exit after kill")
	}
	verify(4, 2)
	admit(events[4:], 0)
	// The server may take a moment to notice the closed connection
	// and release its row locks. Do not rely on a fixed sleep.
	for {
		if err := worker.Drain(ctx); err != nil {
			t.Fatal(err)
		}
		var remaining int64
		if err := db.Model(&model.PendingStreamEvent{}).Where("event_id LIKE ?", id+"-%").Count(&remaining).Error; err != nil {
			t.Fatal(err)
		}
		if remaining == 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("queue did not recover after process death")
		case <-time.After(50*time.Millisecond):
		}
	}
	verify(6, 0)
	admit(events, 0)
	if err := worker.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
	verify(6, 0)
	t.Log("INGEST_PROCESS_CRASH signal=SIGKILL recovered_pending=2 pending=0 duplicate_admissions=0")
}
