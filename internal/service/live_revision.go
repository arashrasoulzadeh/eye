package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const liveRevisionPollInterval = time.Second
const liveRevisionReadTimeout = 2 * time.Second

// Use a fresh opaque token instead of a counter that can collide after a
// database restore. The singleton carries no tenant or session identifiers.
func bumpLiveCacheRevision(tx *gorm.DB) error {
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"revision"}),
	}).Create(&model.LiveCacheRevision{ID:1, Revision:uuid.NewString()}).Error
}

func (h *LiveSessionHub) forgetAllLocked() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id := range h.sessions { h.forgetSessionLocked(id) }
	for id := range h.events { h.forgetSessionLocked(id) }
	for id := range h.subs { h.forgetSessionLocked(id) }
	for id := range h.eventSubs { h.forgetSessionLocked(id) }
}

// ReconcileLiveRevision checks a single durable row while local publication
// is paused. On failure, discard local data rather than retaining a cache
// whose validity cannot be verified. The first read also clears any data
// published before the watcher established its initial baseline.
func (h *LiveSessionHub) ReconcileLiveRevision(ctx context.Context, db *gorm.DB) error {
	unlock := h.lockErasure()
	defer unlock()
	ctx, cancel := context.WithTimeout(ctx, liveRevisionReadTimeout)
	defer cancel()
	var revision model.LiveCacheRevision
	err := db.WithContext(ctx).Where("id = ?", 1).Find(&revision).Error
	if err != nil {
		h.forgetAllLocked()
		h.revisionKnown = false
		return err
	}
	if !h.revisionKnown || revision.Revision != h.observedRevision {
		h.forgetAllLocked()
	}
	h.observedRevision = revision.Revision
	h.revisionKnown = true
	return nil
}

// RunRevisionWatcher is tied to server shutdown. Poll the primary database
// rather than requiring a notification broker or a growing invalidation log.
func (h *LiveSessionHub) RunRevisionWatcher(ctx context.Context, db *gorm.DB, logger *slog.Logger) {
	ticker := time.NewTicker(liveRevisionPollInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil { return }
		if err := h.ReconcileLiveRevision(ctx, db); err != nil && ctx.Err() == nil && logger != nil {
			logger.Warn("live cache revision check failed; local cache cleared", "err", err)
		}
		select {
		case <-ctx.Done(): return
		case <-ticker.C:
		}
	}
}
