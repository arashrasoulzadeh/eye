package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/rankings"
	"gorm.io/gorm"
)

// ComplianceService erases a session, its raw events and attributable
// queue identities and attributable global inference snapshots. Historical aggregate counts and buckets are not
// reconstructed: they lack reliable per-session contribution provenance.
type ComplianceService struct {
	DB *gorm.DB
	Sessions *LiveSessionHub
}

var ErrSessionNotFound = errors.New("session not found")

func (c *ComplianceService) EraseSession(sessionID string) (int64, error) {
	return c.EraseSessionContext(context.Background(), sessionID)
}

func (c *ComplianceService) EraseSessionContext(ctx context.Context, sessionID string) (int64, error) {
	unlock := c.Sessions.lockErasure()
	defer unlock()
	var deleted int64
	err := c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockIngestErasure(tx, true); err != nil { return err }
		var session model.Session
		if err := tx.First(&session, "id = ?", sessionID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) { return ErrSessionNotFound }
			return err
		}
		tenantID := session.TenantID
		if err := lockScoringErasure(tx, tenantID); err != nil { return err }
		if err := rankings.EraseSession(tx,tenantID,sessionID); err != nil { return err }
		if err := eraseSessionInference(tx, session); err != nil { return err }
		owned := tx.Model(&model.IngestReceipt{}).Select("event_id").Where("tenant_id = ? AND session_id = ?", tenantID, sessionID)
		if err := tx.Where("event_id IN (?)", owned).Delete(&model.PendingStreamEvent{}).Error; err != nil { return err }

		// Before ownership metadata was added, only the payload identified
		// pending sessions. Scan in bounded pages without trusting malformed
		// rows or receipts explicitly owned by another tenant/session.
		var cursor string
		first := true
		for {
			var rows []model.PendingStreamEvent
			query := tx.Model(&model.PendingStreamEvent{}).
				Select("pending_stream_events.event_id, pending_stream_events.payload").
				Joins("LEFT JOIN ingest_receipts ON ingest_receipts.event_id = pending_stream_events.event_id").
				Where("(ingest_receipts.tenant_id IS NULL OR ingest_receipts.tenant_id = '' OR ingest_receipts.tenant_id = ?)", tenantID).
				Where("(ingest_receipts.session_id IS NULL OR ingest_receipts.session_id = '')").
				Order("pending_stream_events.event_id").Limit(100)
			if !first { query = query.Where("pending_stream_events.event_id > ?", cursor) }
			if err := query.Find(&rows).Error; err != nil { return err }
			if len(rows) == 0 { break }
			first = false
			cursor = rows[len(rows)-1].EventID
			var ids []string
			for _, row := range rows {
				var event model.Event
				if json.Unmarshal([]byte(row.Payload), &event) == nil && event.EventID == row.EventID && event.TenantID == tenantID && event.SessionID == sessionID {
					ids = append(ids, row.EventID)
				}
			}
			if len(ids) == 0 { continue }
			if err := tx.Where("event_id IN ?", ids).Delete(&model.PendingStreamEvent{}).Error; err != nil { return err }
			if err := tx.Where("event_id IN ? AND (tenant_id IS NULL OR tenant_id = '' OR tenant_id = ?) AND (session_id IS NULL OR session_id = '')", ids, tenantID).Delete(&model.IngestReceipt{}).Error; err != nil { return err }
		}
		rawIDs := tx.Model(&model.Event{}).Select("event_id").Where("tenant_id = ? AND session_id = ?", tenantID, sessionID)
		if err := tx.Where("(tenant_id = ? AND session_id = ?) OR ((tenant_id IS NULL OR tenant_id = '' OR tenant_id = ?) AND (session_id IS NULL OR session_id = '') AND event_id IN (?))", tenantID, sessionID, tenantID, rawIDs).Delete(&model.IngestReceipt{}).Error; err != nil { return err }
		// Membership and assignment rows have no tenant column; session IDs
		// are globally unique, and the session was resolved above.
		if err := tx.Where("session_id = ?", sessionID).Delete(&model.CohortMembership{}).Error; err != nil { return err }
		if err := tx.Where("session_id = ?", sessionID).Delete(&model.ExperimentAssignment{}).Error; err != nil { return err }
		res := tx.Where("tenant_id = ? AND session_id = ?", tenantID, sessionID).Delete(&model.Event{})
		if res.Error != nil { return res.Error }
		deleted = res.RowsAffected
		if err := tx.Where("id = ? AND tenant_id = ?", sessionID, tenantID).Delete(&model.Session{}).Error; err != nil { return err }
		if err := eraseScoringMarkers(tx, tenantID, sessionID); err != nil { return err }
		return bumpLiveCacheRevision(tx)
	})
	if err != nil { return 0, err }
	c.Sessions.forgetSession(sessionID)
	return deleted, nil
}
