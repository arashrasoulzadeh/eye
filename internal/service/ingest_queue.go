package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ingestQueueBatchSize = 50
const ingestQueueEnqueueBatchSize = 50
const ingestQueueMaxPerDrain = 500
const ingestQueueAdaptiveMaxPerDrain = 2000
const ingestQueueDrainSoftBudget = 2 * time.Second
const ingestQueueDrainTimeout = 10 * time.Second
const ingestQueueReadinessMaxAge = 30 * time.Second

// IngestQueue uses the existing pending-event table as a durable buffer.
type IngestQueue struct {
	DB               *gorm.DB
	SetTenantContext func(*gorm.DB, string) error
	Sessions         *LiveSessionHub
	// MinPerDrain optionally raises the legacy ten-percent target, without
	// exceeding the observed depth or the fixed per-cycle cap.
	MinPerDrain int
	// AdaptiveMaxPerDrain opts into draining the observed backlog up to
	// a configured ceiling, rather than a fixed percentage. The existing
	// time budgets and transaction batch size still apply. Zero disables.
	AdaptiveMaxPerDrain int
	// EnforceQuotas counts committed and pending events at admission.
	EnforceQuotas bool
	// MaterializedQuotaUsage requires the opt-in PostgreSQL trigger schema.
	MaterializedQuotaUsage bool
	depth            atomic.Int64
	lastDrainSuccess atomic.Int64
	drainFailed      atomic.Bool
	oldestPending    atomic.Int64
}

func (q *IngestQueue) Depth() int { return int(q.depth.Load()) }

// OldestPendingUnix returns the oldest active queued row observed at the
// last successful drain, or zero when no active rows remain.
func (q *IngestQueue) OldestPendingUnix() float64 {
	return float64(q.oldestPending.Load()) / float64(time.Second)
}

// LastSuccessfulDrainUnix returns a process-local worker heartbeat.
func (q *IngestQueue) LastSuccessfulDrainUnix() float64 {
	return float64(q.lastDrainSuccess.Load()) / float64(time.Second)
}

func (q *IngestQueue) refreshOldestPending(ctx context.Context) error {
	var oldest model.PendingStreamEvent
	result := q.DB.WithContext(ctx).Select("created_at").
		Where("decode_error IS NULL").Order("created_at, event_id").Limit(1).Find(&oldest)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 || oldest.CreatedAt.IsZero() {
		q.oldestPending.Store(0)
	} else {
		q.oldestPending.Store(oldest.CreatedAt.UnixNano())
	}
	return nil
}

// Enqueue inserts bounded batches and returns only the events whose rows
// were actually inserted. The entire request remains one transaction.
func (q *IngestQueue) Enqueue(events []*model.Event, aggregate bool) ([]*model.Event, error) {
	return q.enqueue(events, aggregate, false)
}

// EnqueueForSessions rechecks session existence and ownership in the
// admission transaction, coordinated with tenant erasure.
func (q *IngestQueue) EnqueueForSessions(events []*model.Event, aggregate bool) ([]*model.Event, error) {
	return q.enqueue(events, aggregate, true)
}

func (q *IngestQueue) enqueue(events []*model.Event, aggregate, checkSessions bool) ([]*model.Event, error) {
	accepted := make([]*model.Event, 0, len(events))
	if len(events) == 0 {
		return accepted, nil
	}
	db := q.DB
	var opts []*sql.TxOptions
	if q.EnforceQuotas {
		ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
		defer cancel()
		db=db.WithContext(ctx)
		if db.Dialector.Name()=="postgres" { opts=append(opts,&sql.TxOptions{Isolation:sql.LevelReadCommitted}) }
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockIngestErasure(tx, false); err != nil { return err }
		states := make(map[queueQuotaKey]queueQuota)
		if q.EnforceQuotas {
			if err:=lockQuotaTenants(tx,events);err!=nil { return err }
		}
		for start := 0; start < len(events); {
			end := start
			seen := make(map[string]bool, ingestQueueEnqueueBatchSize)
			// A repeated ID must start a new statement: an earlier row
			// with that ID might lose a content-hash conflict. This keeps
			// the original first-successful-insert semantics.
			for end < len(events) && end-start < ingestQueueEnqueueBatchSize {
				event := events[end]
				if event == nil {
					return fmt.Errorf("nil pending event")
				}
				if seen[event.EventID] {
					break
				}
				seen[event.EventID] = true
				end++
			}
			batch := events[start:end]
			if checkSessions {
				var err error
				batch, err = q.filterExistingSessions(tx, batch)
				if err != nil { return err }
			}
			if len(batch) == 0 { start = end; continue }
			var claimed []*model.Event
			var err error
			if q.EnforceQuotas {
				claimed,err=q.claimWithinQuota(tx,batch,states)
			} else {
				claimed,err=claimIngestReceipts(tx,batch)
			}
			if err != nil {
				return err
			}
			if len(claimed) > 0 {
				inserted, err := insertPendingEvents(tx, claimed, aggregate)
				if err != nil {
					return err
				}
				// Only the receipt-owning writer may insert pending rows.
				// A conflict indicates an unmigrated legacy writer/row.
				if len(inserted) != len(claimed) {
					return fmt.Errorf("pending queue receipt mismatch")
				}
				accepted = append(accepted, inserted...)
			}
			start = end
		}
		return nil
	},opts...)
	if err != nil {
		return nil, err
	}
	return accepted, nil
}

// filterExistingSessions uses bounded per-tenant reads, preserving request order.
func (q *IngestQueue) filterExistingSessions(tx *gorm.DB, events []*model.Event) ([]*model.Event, error) {
	idsByTenant := make(map[string][]string)
	for _, event := range events { idsByTenant[event.TenantID] = append(idsByTenant[event.TenantID], event.SessionID) }
	valid := make(map[string]map[string]bool)
	for tenant, ids := range idsByTenant {
		if tenant == "" { continue }
		if q.SetTenantContext != nil {
			if err := q.SetTenantContext(tx, tenant); err != nil { return nil, err }
		}
		var found []string
		if err := tx.Model(&model.Session{}).Where("tenant_id = ? AND id IN ?", tenant, ids).Pluck("id", &found).Error; err != nil { return nil, err }
		valid[tenant] = make(map[string]bool, len(found))
		for _, id := range found { valid[tenant][id] = true }
	}
	accepted := make([]*model.Event, 0, len(events))
	for _, event := range events { if valid[event.TenantID][event.SessionID] { accepted = append(accepted, event) } }
	return accepted, nil
}

// claimIngestReceipts reserves identity for the lifetime of the receipt.
// The unique constraints serialize retries even across a drain commit.
func claimIngestReceipts(tx *gorm.DB, events []*model.Event) ([]*model.Event, error) {
	var query strings.Builder
	query.WriteString("INSERT INTO ingest_receipts (event_id, content_hash, accepted_at, tenant_id, session_id) VALUES ")
	args := make([]any, 0, len(events)*5)
	now := time.Now()
	for i, event := range events {
		var hash any
		if event.Source != "replay" && event.ContentHash != "" {
			hash = event.ContentHash
		}
		if i > 0 {
			query.WriteByte(',')
		}
		query.WriteString("(?, ?, ?, ?, ?)")
		args = append(args, event.EventID, hash, now, event.TenantID, event.SessionID)
	}
	query.WriteString(" ON CONFLICT DO NOTHING RETURNING event_id")
	var ids []string
	if err := tx.Raw(query.String(), args...).Scan(&ids).Error; err != nil {
		return nil, err
	}
	inserted := make(map[string]bool, len(ids))
	for _, id := range ids {
		inserted[id] = true
	}
	claimed := make([]*model.Event, 0, len(ids))
	for _, event := range events {
		if inserted[event.EventID] {
			claimed = append(claimed, event)
		}
	}
	return claimed, nil
}

// RETURNING reports only successful inserts on both PostgreSQL and SQLite.
// IDs are unique within each statement, so accepted events can be restored
// to their original request order without relying on SQL result ordering.
func insertPendingEvents(tx *gorm.DB, events []*model.Event, aggregate bool) ([]*model.Event, error) {
	var query strings.Builder
	query.WriteString("INSERT INTO pending_stream_events (event_id, payload, created_at, content_hash, skip_aggregate, quota_tenant_id, quota_month, quota_bytes) VALUES ")
	args := make([]any, 0, len(events)*8)
	now := time.Now()
	for i, event := range events {
		payload, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		var hash any
		if event.Source != "replay" && event.ContentHash != "" {
			hash = event.ContentHash
		}
		if i > 0 {
			query.WriteByte(',')
		}
		query.WriteString("(?, ?, ?, ?, ?, ?, ?, ?)")
		var tenant, month, size any
		if event.TenantID != "" && !event.IngestTS.IsZero() {
			tenant = event.TenantID
			month = quotaKey(event).month.Unix()
			size = int64(len(event.Payload)) + int64(len(event.Dims))
		}
		args = append(args, event.EventID, string(payload), now, hash, !aggregate, tenant, month, size)
	}
	query.WriteString(" ON CONFLICT DO NOTHING RETURNING event_id")
	var ids []string
	if err := tx.Raw(query.String(), args...).Scan(&ids).Error; err != nil {
		return nil, err
	}
	inserted := make(map[string]bool, len(ids))
	for _, id := range ids {
		inserted[id] = true
	}
	accepted := make([]*model.Event, 0, len(ids))
	for _, event := range events {
		if inserted[event.EventID] {
			accepted = append(accepted, event)
		}
	}
	return accepted, nil
}

// CheckReady reports whether the durable queue has completed a recent drain.
// Empty queues count as success; a nonempty backlog is not itself a failure.
func (q *IngestQueue) CheckReady(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	last := q.lastDrainSuccess.Load()
	if q.drainFailed.Load() || last == 0 || time.Since(time.Unix(0, last)) > ingestQueueReadinessMaxAge {
		return fmt.Errorf("ingest queue worker not ready")
	}
	return nil
}

func (q *IngestQueue) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer q.drainFailed.Store(true)
	for {
		if ctx.Err() != nil {
			return
		}
		drainCtx, cancel := context.WithTimeout(ctx, ingestQueueDrainTimeout)
		err := q.Drain(drainCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.Error("ingest queue drain failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ingestQueueDrainLimit preserves the ten-percent drain policy, while bounding
// each cycle independently of the size of the backlog.
func ingestQueueDrainLimit(depth int64) int64 {
	if depth <= 0 {
		return 0
	}
	// Avoid overflow when rounding a very large count upwards.
	limit := depth / 10
	if depth % 10 != 0 {
		limit++
	}
	return min(limit, ingestQueueMaxPerDrain)
}

func (q *IngestQueue) drainLimit(depth int64) int64 {
	if depth <= 0 {
		return 0
	}
	if q.AdaptiveMaxPerDrain > 0 {
		return min(depth, int64(min(q.AdaptiveMaxPerDrain, ingestQueueAdaptiveMaxPerDrain)))
	}
	return min(depth, ingestQueueMaxPerDrain, max(ingestQueueDrainLimit(depth), int64(q.MinPerDrain)))
}

func (q *IngestQueue) Drain(ctx context.Context) (err error) {
	defer func() {
		if err != nil || ctx.Err() != nil {
			q.drainFailed.Store(true)
			return
		}
		q.lastDrainSuccess.Store(time.Now().UnixNano())
		q.drainFailed.Store(false)
	}()
	var depth int64
	if err := q.DB.WithContext(ctx).Model(&model.PendingStreamEvent{}).Where("decode_error IS NULL").Count(&depth).Error; err != nil {
		return err
	}
	q.depth.Store(depth)
	started := time.Now()
	for remaining := q.drainLimit(depth); remaining > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Yield between committed batches instead of exhausting the worker's
		// hard timeout during a large backlog. The next cycle resumes safely.
		if time.Since(started) >= ingestQueueDrainSoftBudget {
			break
		}
		processed, err := q.drainBatch(ctx, int(min(remaining, ingestQueueBatchSize)))
		if err != nil {
			return err
		}
		if processed == 0 {
			break
		}
		remaining -= int64(processed)
		q.depth.Add(-int64(processed))
	}
	return q.refreshOldestPending(ctx)
}

func (q *IngestQueue) drainBatch(ctx context.Context, limit int) (int, error) {
	unlock := q.Sessions.lockPublication()
	defer unlock()
	var rows []model.PendingStreamEvent
	type notification struct {
		event   *model.Event
		session *model.Session
	}
	var notifications []notification
	err := q.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockIngestErasure(tx, false); err != nil { return err }
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("decode_error IS NULL").Order("created_at, event_id").Limit(limit).Find(&rows).Error; err != nil {
			return err
		}
		ids := make([]string, 0, len(rows))
		events := make([]*model.Event, 0, len(rows))
		skipAggregate := make([]bool, 0, len(rows))
		for _, row := range rows {
			var event model.Event
			decodeErr := json.Unmarshal([]byte(row.Payload), &event)
			if decodeErr != nil || event.EventID != row.EventID || event.EventID == "" || event.TenantID == "" {
				// Keep malformed legacy rows for inspection while allowing
				// later events to drain. Avoid recording payload contents.
				err := tx.Model(&row).Update("decode_error", "invalid pending event payload or identity").Error
				if err != nil {
					return err
				}
				continue
			}
			events = append(events, &event)
			skipAggregate = append(skipAggregate, row.SkipAggregate)
			ids = append(ids, row.EventID)
		}
		// Workers can claim interleaved batches using SKIP LOCKED. Serialize
		// writes for overlapping tenants in a consistent advisory-lock order,
		// independently of admission locks. This prevents worker-to-worker
		// lock inversions across session, aggregate, bucket and usage rows.
		if err := lockDrainTenants(tx, events); err != nil { return err }
		for start := 0; start < len(events); {
			end := start + 1
			for end < len(events) && events[end].TenantID == events[start].TenantID {
				end++
			}
			inserted, sessions, err := q.insertEvents(tx, events[start:end])
			if err != nil {
				return err
			}
			var newEvents, aggregateEvents []*model.Event
			for i := start; i < end; i++ {
				event := events[i]
				if !inserted[event.EventID] {
					continue
				}
				newEvents = append(newEvents, event)
				if !skipAggregate[i] {
					aggregateEvents = append(aggregateEvents, event)
				}
			}
			if err := upsertQueuedAggregates(tx, aggregateEvents); err != nil {
				return err
			}
			if q.Sessions != nil {
				for _, event := range newEvents {
					if session := sessions[event.SessionID]; session != nil {
						notifications = append(notifications, notification{event, session})
					}
				}
			}
			if err := UpsertEventBuckets(tx, newEvents...); err != nil {
				return err
			}
			start = end
		}
		if len(ids) == 0 {
			return nil
		}
		return tx.Delete(&model.PendingStreamEvent{}, "event_id IN ?", ids).Error
	})
	if err != nil {
		return 0, err
	}
	if q.Sessions != nil {
		published := make(map[*model.Session]bool)
		for _, item := range notifications {
			if !published[item.session] {
				q.Sessions.Update(item.session)
				published[item.session] = true
			}
			q.Sessions.AddEvent(item.event.SessionID, item.event)
		}
	}
	return len(rows), nil
}

// insertEvents scopes each multi-row insert to one tenant. Already-persisted
// IDs can be present in the pending table after upgrading from the old worker.
func (q *IngestQueue) insertEvents(tx *gorm.DB, events []*model.Event) (map[string]bool, map[string]*model.Session, error) {
	if q.SetTenantContext != nil {
		if err := q.SetTenantContext(tx, events[0].TenantID); err != nil {
			return nil, nil, err
		}
	}
	ids := make([]string, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.EventID)
	}
	var existing []string
	if err := tx.Model(&model.Event{}).Where("event_id IN ?", ids).Pluck("event_id", &existing).Error; err != nil {
		return nil, nil, err
	}
	inserted := make(map[string]bool, len(events))
	for _, id := range existing {
		inserted[id] = false
	}
	newEvents := make([]*model.Event, 0, len(events)-len(existing))
	for _, event := range events {
		if _, exists := inserted[event.EventID]; !exists {
			newEvents = append(newEvents, event)
			inserted[event.EventID] = true
		}
	}
	// The atomic session counter update reserves one contiguous range per
	// session. Its row lock (and the existing tenant drain lock) is held
	// until the event inserts, counters and queue removal commit together.
	// Unlike admission/client timestamps, these numbers cannot be overtaken
	// by a later committed drain for the same session.
	sessions, err := updateQueuedSessions(tx, events[0].TenantID, newEvents)
	if err != nil { return nil, nil, err }
	next := make(map[string]int64, len(sessions))
	for id, session := range sessions { next[id] = session.EventCount + 1 }
	for _, event := range newEvents {
		if _, ok := next[event.SessionID]; ok { next[event.SessionID]-- }
	}
	for _, event := range newEvents {
		event.LiveSequence = 0
		if sequence, ok := next[event.SessionID]; ok {
			event.LiveSequence = sequence
			next[event.SessionID]++
		}
	}
	if len(newEvents) > 0 {
		if err := tx.Create(&newEvents).Error; err != nil {
			return nil, nil, err
		}
	}
	return inserted, sessions, nil
}

// upsertQueuedAggregates combines duplicate keys into one row before the
// upsert (PostgreSQL disallows updating the same conflict target twice).
func upsertQueuedAggregates(tx *gorm.DB, events []*model.Event) error {
	if len(events) == 0 {
		return nil
	}
	type key struct { tenant, name, dims string }
	counts := make(map[key]int64)
	for _, event := range events {
		counts[key{event.TenantID, event.EventName, event.Dims}]++
	}
	rows := make([]model.AggregateCount, 0, len(counts))
	now := time.Now().Unix()
	for k, count := range counts {
		rows = append(rows, model.AggregateCount{TenantID: k.tenant, EventName: k.name, DimsKey: k.dims, Count: count, UpdatedAt: now})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.TenantID != b.TenantID { return a.TenantID < b.TenantID }
		if a.EventName != b.EventName { return a.EventName < b.EventName }
		return a.DimsKey < b.DimsKey
	})
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "event_name"}, {Name: "dims_key"}},
		DoUpdates: clause.Assignments(map[string]any{
			"count": gorm.Expr("aggregate_counts.count + excluded.count"),
			"updated_at": gorm.Expr("excluded.updated_at"),
		}),
	}).Create(&rows).Error
}

// updateQueuedSessions increments each affected session once per tenant
// group. Ordering session IDs also reduces lock-order inversions.
func updateQueuedSessions(tx *gorm.DB, tenantID string, events []*model.Event) (map[string]*model.Session, error) {
	counts := make(map[string]int64)
	for _, event := range events {
		if event.SessionID != "" {
			counts[event.SessionID]++
		}
	}
	ids := make([]string, 0, len(counts))
	for id := range counts { ids = append(ids, id) }
	sort.Strings(ids)
	sessions := make(map[string]*model.Session, len(ids))
	now := time.Now()
	for _, id := range ids {
		var session model.Session
		result := tx.Model(&session).Clauses(clause.Returning{}).
			Where("id = ? AND tenant_id = ?", id, tenantID).
			Updates(map[string]any{"event_count": gorm.Expr("event_count + ?", counts[id]), "last_seen": now})
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected > 0 {
			sessions[id] = &session
		}
	}
	return sessions, nil
}

func updateQueuedEventCounts(tx *gorm.DB, event *model.Event, skipAggregate bool) (*model.Session, error) {
	if !skipAggregate {
		if err := upsertQueuedAggregates(tx, []*model.Event{event}); err != nil {
			return nil, err
		}
	}
	sessions, err := updateQueuedSessions(tx, event.TenantID, []*model.Event{event})
	return sessions[event.SessionID], err
}
