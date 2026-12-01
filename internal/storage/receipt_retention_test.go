package storage

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestReceiptRetentionSQLite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := repository.New(db).Migrate(); err != nil { t.Fatal(err) }
	testReceiptRetention(t, db)
}

func TestPostgresReceiptRetention(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" { t.Skip("DATABASE_URL required") }
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	testReceiptRetention(t, db)
}

func testReceiptRetention(t *testing.T, db *gorm.DB) {
	t.Helper()
	prefix := uuid.NewString()
	cutoff := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	old := cutoff.Add(-time.Hour)
	bad := "invalid payload"
	pending := []model.PendingStreamEvent{
		{EventID: prefix+"-pending", CreatedAt: old},
		{EventID: prefix+"-quarantined", CreatedAt: old, DecodeError: &bad},
	}
	defer func() {
		if err := db.Where("event_id LIKE ?", prefix+"%").Delete(&model.PendingStreamEvent{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
		if err := db.Where("event_id LIKE ?", prefix+"%").Delete(&model.IngestReceipt{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
	}()
	if err := db.Create(&pending).Error; err != nil { t.Fatal(err) }
	receipts := []model.IngestReceipt{
		{EventID: pending[0].EventID, AcceptedAt: old},
		{EventID: pending[1].EventID, AcceptedAt: old},
		{EventID: prefix+"-boundary", AcceptedAt: cutoff},
		{EventID: prefix+"-fresh", AcceptedAt: cutoff.Add(time.Second)},
	}
	for i := 0; i < receiptCleanupBatch+1; i++ {
		receipts = append(receipts, model.IngestReceipt{EventID: fmt.Sprintf("%s-expired-%04d", prefix, i), AcceptedAt: old})
	}
	if err := db.CreateInBatches(&receipts, 100).Error; err != nil { t.Fatal(err) }
	ctx := context.Background()
	if n, err := DeleteExpiredIngestReceipts(ctx, db, cutoff); err != nil || n != receiptCleanupBatch { t.Fatalf("first cleanup: %d %v", n, err) }
	if n, err := DeleteExpiredIngestReceipts(ctx, db, cutoff); err != nil || n != 1 { t.Fatalf("second cleanup: %d %v", n, err) }
	if n, err := DeleteExpiredIngestReceipts(ctx, db, cutoff); err != nil || n != 0 { t.Fatalf("third cleanup: %d %v", n, err) }
	var count int64
	if err := db.Model(&model.IngestReceipt{}).Where("event_id LIKE ?", prefix+"%").Count(&count).Error; err != nil || count != 4 { t.Fatalf("protected receipts: %d %v", count, err) }
	for _, receipt := range receipts[:4] {
		if err := db.First(&model.IngestReceipt{}, "event_id = ?", receipt.EventID).Error; err != nil { t.Fatalf("protected receipt deleted: %s %v", receipt.EventID, err) }
	}
	if err := db.Model(&model.PendingStreamEvent{}).Where("event_id LIKE ?", prefix+"%").Count(&count).Error; err != nil || count != 2 { t.Fatalf("pending rows: %d %v", count, err) }
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := DeleteExpiredIngestReceipts(canceled, db, cutoff); err == nil { t.Fatal("canceled cleanup did not fail") }
}

func TestPostgresReceiptCleanupCapacity(t *testing.T) {
	if os.Getenv("EYE_RUN_INGEST_LOAD") != "1" { t.Skip("opt in on a disposable integration database") }
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" { t.Fatal("DATABASE_URL required") }
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	var count int64
	if err := db.Model(&model.IngestReceipt{}).Count(&count).Error; err != nil || count != 0 { t.Fatalf("cleanup load test requires empty receipt table: %d %v", count, err) }
	prefix := uuid.NewString()
	defer func() {
		if err := db.Where("event_id LIKE ?", prefix+"%").Delete(&model.IngestReceipt{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
	}()
	cutoff := time.Now().UTC().Add(-time.Hour)
	const size = 10000
	receipts := make([]model.IngestReceipt, size)
	for i := range receipts {
		receipts[i] = model.IngestReceipt{EventID: fmt.Sprintf("%s-%05d", prefix, i), AcceptedAt: cutoff.Add(-time.Hour)}
	}
	if err := db.CreateInBatches(&receipts, 500).Error; err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	var removed int64
	for i := 0; i < receiptCleanupMaxBatches; i++ {
		n, err := DeleteExpiredIngestReceipts(ctx, db, cutoff)
		if err != nil { t.Fatal(err) }
		if n != receiptCleanupBatch { t.Fatalf("cleanup batch %d: %d", i, n) }
		removed += n
	}
	elapsed := time.Since(start)
	t.Logf("RECEIPT_CLEANUP rows=%d seconds=%.3f delete_rows_per_second=%.2f", removed, elapsed.Seconds(), float64(removed)/elapsed.Seconds())
	if err := db.Model(&model.IngestReceipt{}).Count(&count).Error; err != nil || count != 0 { t.Fatalf("remaining receipts: %d %v", count, err) }
}

func TestPostgresReceiptCleanupSkipsLockedRows(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" { t.Skip("DATABASE_URL required") }
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	pool.SetMaxOpenConns(4)
	prefix := uuid.NewString()
	cutoff := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	lockedID, freeID := prefix+"-locked", prefix+"-free"
	defer func() {
		if err := db.Where("event_id IN ?", []string{lockedID, freeID}).Delete(&model.IngestReceipt{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
	}()
	if err := db.Create(&[]model.IngestReceipt{
		{EventID: lockedID, AcceptedAt: cutoff.Add(-2*time.Hour)},
		{EventID: freeID, AcceptedAt: cutoff.Add(-time.Hour)},
	}).Error; err != nil { t.Fatal(err) }
	tx := db.Begin()
	if tx.Error != nil { t.Fatal(tx.Error) }
	defer tx.Rollback()
	var receipt model.IngestReceipt
	if err := tx.Raw("SELECT * FROM ingest_receipts WHERE event_id = ? FOR UPDATE", lockedID).Scan(&receipt).Error; err != nil { t.Fatal(err) }
	if receipt.EventID != lockedID { t.Fatal("failed to lock fixture") }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if n, err := DeleteExpiredIngestReceipts(ctx, db, cutoff); err != nil || n != 1 { t.Fatalf("skip locked: %d %v", n, err) }
	var count int64
	if err := db.Model(&model.IngestReceipt{}).Where("event_id = ?", lockedID).Count(&count).Error; err != nil || count != 1 { t.Fatalf("locked receipt: %d %v", count, err) }
	if err := tx.Commit().Error; err != nil { t.Fatal(err) }
	if n, err := DeleteExpiredIngestReceipts(ctx, db, cutoff); err != nil || n != 1 { t.Fatalf("cleanup unlocked receipt: %d %v", n, err) }
}
