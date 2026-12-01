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
