package service

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
)

// StreamIngestPipeline validates and dedups events synchronously (the same
// correctness checks IngestService makes), then publishes accepted events
// onto a StreamProducer instead of inserting them directly. A consumer
// worker (started elsewhere by calling a StreamConsumer's Start with
// p.Consume as the handler) performs the actual DB insert, session bump, and
// materialized aggregate update — decoupling the ingest request path from
// storage, which is Phase 7's goal.
type StreamIngestPipeline struct {
	Queue   *IngestQueue
	// ScopedPreflight is used only for tenant-authenticated durable admission.
	ScopedPreflight *gorm.DB
	Repo    *repository.Repo
	DB      *gorm.DB
	QueueDB *gorm.DB
	// SetTenantContext scopes the consumer transaction for PostgreSQL RLS.
	// It is nil for SQLite/dev deployments.
	SetTenantContext func(*gorm.DB, string) error
	Producer         StreamProducer
	// TierLimiter, if set, applies the same per-tenant tier limit as the
	// synchronous ingest path after the session resolves the tenant.
	TierLimiter  TenantLimiter
	QuotaLimiter QuotaLimiter
	// Sessions, if set, broadcasts per-session updates (EventCount, LastSeen)
	// to subscribers via the LiveSessionHub. Nil means no live-session
	// tracking, so existing callers/tests that don't set it are unaffected.
	Sessions   *LiveSessionHub
	PIIFields  []string
	DetectPII  bool
	SchemaMode string
}

// Ingest has the same accepted/rejected contract as IngestService.Ingest,
// but queues accepted events for async processing instead of writing them
// inline.
func (p *StreamIngestPipeline) Ingest(events []map[string]any) (int, int) {
	return p.ingestForTenant("", events)
}

func (p *StreamIngestPipeline) IngestForTenant(tenantID string, events []map[string]any) (int, int) {
	if tenantID == "" { return 0, len(events) }
	return p.ingestForTenant(tenantID, events)
}

func (p *StreamIngestPipeline) ingestForTenant(tenantID string, events []map[string]any) (int, int) {
	var queued []*model.Event
	var accepted, rejected int
	if tenantID != "" && p.ScopedPreflight != nil {
		if p.Queue == nil || p.SetTenantContext == nil { return 0,len(events) }
		err := runScopedIngestPreflight(p.ScopedPreflight, p.SetTenantContext, tenantID, func(tx *gorm.DB) {
			scoped := *p
			scoped.Repo = repository.New(tx)
			if p.QuotaLimiter != nil { scoped.QuotaLimiter = &TenantQuotaLimiter{DB:tx} }
			queued, accepted, rejected = scoped.prepareIngest(tenantID, events)
		})
		if err != nil { return 0,len(events) }
		// Historical events predating durable receipts still require a
		// global identity check. Only IDs are read via the runtime pool.
		var conflicts int
		queued, conflicts, err = filterHistoricalEventIDs(p.Repo.DB, queued)
		if err != nil { return 0,len(events) }
		rejected += conflicts
	} else {
		queued, accepted, rejected = p.prepareIngest(tenantID, events)
	}
	if len(queued) > 0 {
		stored, err := p.Queue.EnqueueForSessions(queued, true)
		if err != nil {
			return accepted, rejected + len(queued)
		}
		accepted += len(stored)
		rejected += len(queued) - len(stored)
	}
	return accepted, rejected
}

func (p *StreamIngestPipeline) prepareIngest(tenantID string, events []map[string]any) ([]*model.Event, int, int) {
	accepted, rejected := 0, 0
	var queued []*model.Event
	for _, e := range events {
		sid, _ := e["session_id"].(string)
		eid, _ := e["event_id"].(string)
		name, nameOK := e["event_name"].(string)
		ts, tsOK := e["client_ts"].(float64)
		eventVersion := 1
		if rawVersion, ok := e["event_version"].(float64); ok {
			eventVersion = int(rawVersion)
		}
		if sid == "" || eid == "" || !nameOK || name == "" || !tsOK || eventVersion < 1 {
			rejected++
			continue
		}
		if p.Repo.EventExists(sid, eid) {
			rejected++
			continue
		}
		sess, err := p.Repo.GetSession(sid)
		if err != nil || (tenantID != "" && sess.TenantID != tenantID) {
			rejected++
			continue
		}
		if p.TierLimiter != nil {
			tier := ""
			if tenant, terr := loadIngestTenant(p.Repo.DB, sess.TenantID); terr == nil {
				tier = tenant.Tier
			}
			if !p.TierLimiter.Allow(sess.TenantID, tier) {
				rejected++
				continue
			}
		}
		if p.SchemaMode == "reject_versioned" && !validateVersionedAdmission(p.Repo.DB, sess.TenantID, name, e, p.PIIFields, p.DetectPII) {
			rejected++
			continue
		}
		if p.SchemaMode == "reject" {
			var schema model.Schema
			if err := p.Repo.DB.Where("tenant_id = ? AND name = ?", sess.TenantID, name).Order("version desc").First(&schema).Error; err == nil {
				payloadMap, ok := e["payload"].(map[string]any)
				if !ok {
					rejected++
					continue
				}
				redactedPayload, _ := ApplyPIIPolicy(payloadMap,p.PIIFields,p.DetectPII).(map[string]any)
				if errs, validationErr := ValidateEventAgainstSchema(redactedPayload, &schema); validationErr != nil || len(errs) > 0 {
					rejected++
					continue
				}
			}
		}
		payload, _ := json.Marshal(ApplyPIIPolicy(e["payload"],p.PIIFields,p.DetectPII))
		dims, _ := json.Marshal(ApplyPIIPolicy(e["dims"],p.PIIFields,p.DetectPII))
		userID := ""
		if !identityPIISuppressed(p.PIIFields) { userID=eventUserID(e) }
		source, _ := e["source"].(string)
		if source == "" {
			source = "client"
		}
		ev := &model.Event{
			EventID: eid, SessionID: sid, TenantID: sess.TenantID,
			EventName: name, ClientTS: int64(ts), EventVersion: eventVersion, IngestTS: time.Now(),
			Payload: string(payload), Dims: string(dims), Source: source,
			UserID: userID,
		}
		if p.QuotaLimiter != nil && (p.Queue == nil || !p.Queue.EnforceQuotas) && !p.QuotaLimiter.Allow(ev.TenantID, int64(len(payload)+len(dims))) {
			rejected++
			continue
		}
		ev.ContentHash = eventContentHash(ev.TenantID, ev.SessionID, ev.EventName, ev.ClientTS, payload, dims)
		if source != "replay" && p.Repo.EventContentExists(ev.ContentHash) {
			rejected++
			continue
		}
		if p.Queue != nil {
			queued = append(queued, ev)
			continue
		}
		if p.QueueDB != nil {
			encoded, _ := json.Marshal(ev)
			if err := p.QueueDB.Where("event_id = ?", ev.EventID).FirstOrCreate(&model.PendingStreamEvent{EventID: ev.EventID, Payload: string(encoded), CreatedAt: time.Now()}).Error; err != nil {
				rejected++
				continue
			}
		}
		if err := p.Producer.Publish(StreamMessage{Event: ev}); err != nil {
			rejected++
			continue
		}
		accepted++
	}
	return queued, accepted, rejected
}

// Consume is the per-message handler a StreamConsumer worker runs: insert
// the event, bump the session's event count, and fold the event into the
// materialized per-(tenant, event_name, dims) aggregate count.
func (p *StreamIngestPipeline) Consume(msg StreamMessage) error {
	unlock := p.Sessions.lockPublication()
	defer unlock()
	ev := msg.Event
	if p.SetTenantContext == nil {
		if err := p.Repo.InsertEvent(ev); err != nil {
			return err
		}
		if err := UpsertEventBuckets(p.DB, ev); err != nil {
			return err
		}
		if sess, err := p.Repo.GetSession(ev.SessionID); err == nil {
			sess.EventCount++
			sess.LastSeen = time.Now()
			_ = p.Repo.UpdateSession(sess)
			if p.Sessions != nil {
				p.Sessions.Update(sess)
				p.Sessions.AddEvent(ev.SessionID, ev)
			}
		}
		err := UpsertAggregateCount(p.DB, ev.TenantID, ev.EventName, ev.Dims)
		if err == nil && p.QueueDB != nil {
			p.QueueDB.Delete(&model.PendingStreamEvent{}, "event_id = ?", ev.EventID)
		}
		return err
	}

	tx := p.DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if err := p.SetTenantContext(tx, ev.TenantID); err != nil {
		tx.Rollback()
		return err
	}
	txRepo := repository.New(tx)
	if err := txRepo.InsertEvent(ev); err != nil {
		tx.Rollback()
		return err
	}
	if err := UpsertEventBuckets(tx, ev); err != nil {
		tx.Rollback()
		return err
	}
	var session *model.Session
	if sess, err := txRepo.GetSession(ev.SessionID); err == nil {
		sess.EventCount++
		sess.LastSeen = time.Now()
		if err := txRepo.UpdateSession(sess); err != nil {
			tx.Rollback()
			return err
		}
		session = sess
	}
	if err := UpsertAggregateCount(tx, ev.TenantID, ev.EventName, ev.Dims); err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	if p.Sessions != nil && session != nil {
		p.Sessions.Update(session)
		p.Sessions.AddEvent(ev.SessionID, ev)
	}
	if p.QueueDB != nil {
		p.QueueDB.Delete(&model.PendingStreamEvent{}, "event_id = ?", ev.EventID)
	}
	return nil
}

func (p *StreamIngestPipeline) ReplayPending(producer StreamProducer) error {
	if p.QueueDB == nil {
		return nil
	}
	var pending []model.PendingStreamEvent
	if err := p.QueueDB.Order("created_at asc").Find(&pending).Error; err != nil {
		return err
	}
	for _, item := range pending {
		var ev model.Event
		if err := json.Unmarshal([]byte(item.Payload), &ev); err != nil {
			continue
		}
		if err := producer.Publish(StreamMessage{Event: &ev}); err != nil {
			return err
		}
	}
	return nil
}
