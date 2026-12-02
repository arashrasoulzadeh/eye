package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

var ErrTenantDataNotFound = errors.New("tenant not found")

// PostgreSQL queue writers take a shared transaction lock before touching
// receipts or pending rows; erasure takes the same lock exclusively. SQLite
// relies on its transactional single-writer semantics (a competing upgrade
// from a stale read transaction fails rather than committing stale writes).
func lockIngestErasure(tx *gorm.DB, exclusive bool) error {
	if tx.Dialector.Name() != "postgres" { return nil }
	const key int64 = 0x4559454552415345
	if exclusive {
		return tx.Exec("SELECT pg_advisory_xact_lock(?)", key).Error
	}
	return tx.Exec("SELECT pg_advisory_xact_lock_shared(?)", key).Error
}

// EraseTenantAnalytics removes raw events, core session/schema/question data,
// durable queue identities, event-derived counts, memberships and global
// inference snapshots in one transaction.
// This is not a full account deletion or external backup erasure operation.
func EraseTenantAnalytics(ctx context.Context, db *gorm.DB, tenantID string) (map[string]int64, error) {
	return EraseTenantAnalyticsWithHub(ctx, db, tenantID, nil)
}

func EraseTenantAnalyticsWithHub(ctx context.Context, db *gorm.DB, tenantID string, hub *LiveSessionHub) (map[string]int64, error) {
	unlock := hub.lockErasure()
	defer unlock()
	result := make(map[string]int64)
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockIngestErasure(tx, true); err != nil { return err }
		var tenant model.Tenant
		if err := tx.First(&tenant, "id = ?", tenantID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) { return ErrTenantDataNotFound }
			return err
		}
		if err := lockScoringErasure(tx, tenantID); err != nil { return err }
		if err := eraseTenantDerivedRows(tx, tenantID, result); err != nil { return err }
		// New receipts have explicit ownership. Older receipts can be
		// identified through their retained raw event or pending payload.
		owned := tx.Model(&model.IngestReceipt{}).Select("event_id").Where("tenant_id = ?", tenantID)
		rawIDs := tx.Model(&model.Event{}).Select("event_id").Where("tenant_id = ?", tenantID)
		deleted := tx.Where("event_id IN (?)", owned).Delete(&model.PendingStreamEvent{})
		if deleted.Error != nil { return deleted.Error }
		result["pending_stream_events"] += deleted.RowsAffected

		// Keyset scan only unattributed legacy pending rows; malformed rows
		// with unknown ownership must not be deleted on a tenant's behalf.
		var cursor string
		first := true
		for {
			var rows []model.PendingStreamEvent
			query := tx.Model(&model.PendingStreamEvent{}).
				Select("pending_stream_events.event_id, pending_stream_events.payload").
				Joins("LEFT JOIN ingest_receipts ON ingest_receipts.event_id = pending_stream_events.event_id").
				Where("(ingest_receipts.tenant_id IS NULL OR ingest_receipts.tenant_id = '')").
				Order("pending_stream_events.event_id").Limit(100)
			if !first { query = query.Where("pending_stream_events.event_id > ?", cursor) }
			if err := query.Find(&rows).Error; err != nil { return err }
			if len(rows) == 0 { break }
			first = false
			cursor = rows[len(rows)-1].EventID
			var ids []string
			for _, row := range rows {
				var event model.Event
				if json.Unmarshal([]byte(row.Payload), &event) == nil && event.EventID == row.EventID && event.TenantID == tenantID {
					ids = append(ids, row.EventID)
				}
			}
			if len(ids) == 0 { continue }
			deleted = tx.Where("event_id IN ?", ids).Delete(&model.PendingStreamEvent{})
			if deleted.Error != nil { return deleted.Error }
			result["pending_stream_events"] += deleted.RowsAffected
			deleted = tx.Where("event_id IN ? AND (tenant_id IS NULL OR tenant_id = '')", ids).Delete(&model.IngestReceipt{})
			if deleted.Error != nil { return deleted.Error }
			result["ingest_receipts"] += deleted.RowsAffected
		}
		deleted = tx.Where("tenant_id = ? OR ((tenant_id IS NULL OR tenant_id = '') AND event_id IN (?))", tenantID, rawIDs).Delete(&model.IngestReceipt{})
		if deleted.Error != nil { return deleted.Error }
		result["ingest_receipts"] += deleted.RowsAffected
		for _, item := range []struct { name string; model any }{
			{"events", &model.Event{}},
			{"event_buckets", &model.EventBucket{}},
			{"compacted_event_buckets", &model.CompactedEventBucket{}},
			{"aggregate_counts", &model.AggregateCount{}},
			{"sessions", &model.Session{}},
			{"schemas", &model.Schema{}},
			{"questions", &model.Question{}},
		} {
			deleted = tx.Where("tenant_id = ?", tenantID).Delete(item.model)
			if deleted.Error != nil { return deleted.Error }
			result[item.name] = deleted.RowsAffected
		}
		if err := eraseScoringMarkers(tx, tenantID, ""); err != nil { return err }
		return bumpLiveCacheRevision(tx)
	})
	if err != nil { return nil, err }
	hub.forgetTenant(tenantID)
	return result, nil
}
