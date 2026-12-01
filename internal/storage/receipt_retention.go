package storage

import (
	"context"
	"log/slog"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/metrics"
	"gorm.io/gorm"
)

const receiptCleanupBatch = 1000
const receiptCleanupMaxBatches = 10

// DeleteExpiredIngestReceipts removes a bounded number of old admission
// identities. Pending and quarantined queue rows keep their receipts.
func DeleteExpiredIngestReceipts(ctx context.Context, db *gorm.DB, cutoff time.Time) (int64, error) {
	if db.Dialector.Name() == "postgres" {
		// Select the candidate IDs once and skip receipts locked by
		// another cleanup or admission transaction.
		result := db.WithContext(ctx).Exec(`
WITH candidates AS MATERIALIZED (
	SELECT r.event_id FROM ingest_receipts r
	WHERE r.accepted_at < ?
	AND NOT EXISTS (SELECT 1 FROM pending_stream_events p WHERE p.event_id = r.event_id)
	ORDER BY r.accepted_at, r.event_id
	LIMIT ?
	FOR UPDATE OF r SKIP LOCKED
)
DELETE FROM ingest_receipts r
USING candidates c
WHERE r.event_id = c.event_id
AND r.accepted_at < ?
AND NOT EXISTS (SELECT 1 FROM pending_stream_events p WHERE p.event_id = r.event_id)
`, cutoff, receiptCleanupBatch, cutoff)
		return result.RowsAffected, result.Error
	}
	result := db.WithContext(ctx).Exec(`
DELETE FROM ingest_receipts
WHERE event_id IN (
	SELECT r.event_id FROM ingest_receipts r
	WHERE r.accepted_at < ?
	AND NOT EXISTS (SELECT 1 FROM pending_stream_events p WHERE p.event_id = r.event_id)
	ORDER BY r.accepted_at, r.event_id
	LIMIT ?
)
AND accepted_at < ?
AND NOT EXISTS (SELECT 1 FROM pending_stream_events p WHERE p.event_id = ingest_receipts.event_id)
`, cutoff, receiptCleanupBatch, cutoff)
	return result.RowsAffected, result.Error
}

// RunIngestReceiptRetentionJob performs bounded cleanup independently of
// the raw-event retention policy. Zero disables cleanup.
func RunIngestReceiptRetentionJob(ctx context.Context, db *gorm.DB, retention time.Duration, logger *slog.Logger) {
	if retention <= 0 {
		return
	}
	ticker := time.NewTicker(10*time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		work, cancel := context.WithTimeout(ctx, 5*time.Second)
		cutoff := time.Now().Add(-retention)
		var total int64
		for i := 0; i < receiptCleanupMaxBatches; i++ {
			n, err := DeleteExpiredIngestReceipts(work, db, cutoff)
			if err != nil {
				if ctx.Err() == nil {
					metrics.IngestReceiptCleanupErrors.Inc()
				}
				if logger != nil && ctx.Err() == nil {
					logger.Error("ingest receipt cleanup failed", "err", err)
				}
				break
			}
			total += n
			if n < receiptCleanupBatch {
				break
			}
		}
		cancel()
		metrics.IngestReceiptCleanupDeleted.Add(float64(total))
		if total == receiptCleanupBatch*receiptCleanupMaxBatches {
			metrics.IngestReceiptCleanupSaturated.Inc()
		}
		if logger != nil && total > 0 {
			logger.Info("expired ingest receipts deleted", "count", total)
		}
	}
}
