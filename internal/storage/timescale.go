package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

// TimescaleRepo is a GORM-backed Repository implementation. In dev it runs
// against SQLite; in prod the same code runs against a TimescaleDB
// hypertable (see "Dev overrides" at the top of phases.md) - RLS and
// hypertable-specific migrations are Postgres/Timescale-only and are not
// applicable (and not exercised) against the dev SQLite database.
type TimescaleRepo struct{ DB *gorm.DB }

func NewTimescaleRepo(db *gorm.DB) *TimescaleRepo { return &TimescaleRepo{DB: db} }

func (r *TimescaleRepo) Migrate() error {
	return r.DB.AutoMigrate(&model.Tenant{}, &model.Session{}, &model.Event{}, &model.Schema{})
}

func (r *TimescaleRepo) InsertEvents(events []*model.Event) error {
	if len(events) == 0 {
		return nil
	}
	return r.DB.Create(&events).Error
}

func (r *TimescaleRepo) GetEvents(tenantID, sessionID string, limit int) ([]model.Event, error) {
	var events []model.Event
	q := r.DB.Model(&model.Event{})
	if tenantID != "" {
		q = q.Where("tenant_id = ?", tenantID)
	}
	if sessionID != "" {
		q = q.Where("session_id = ?", sessionID)
	}
	if limit <= 0 {
		limit = 100
	}
	if err := q.Order("ingest_ts asc").Limit(limit).Find(&events).Error; err != nil {
		return nil, err
	}
	return events, nil
}

func (r *TimescaleRepo) CreateSession(s *model.Session) error { return r.DB.Create(s).Error }

func (r *TimescaleRepo) GetSession(id string) (*model.Session, error) {
	var s model.Session
	if err := r.DB.First(&s, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *TimescaleRepo) DeleteExpiredEvents(retention time.Duration) (int64, error) {
	if retention <= 0 {
		return 0, errors.New("retention window must be positive")
	}
	cutoff := time.Now().Add(-retention)
	res := r.DB.Where("ingest_ts < ?", cutoff).Delete(&model.Event{})
	return res.RowsAffected, res.Error
}

// DeleteExpiredEventsByType applies a specific TTL to each named event type.
// Event types absent from the policy are left untouched so callers can layer
// type-specific retention over a separate global retention pass.
func (r *TimescaleRepo) DeleteExpiredEventsByType(policy map[string]time.Duration) (int64, error) {
	var deleted int64
	for eventName, retention := range policy {
		if eventName == "" || retention <= 0 {
			continue
		}
		result := r.DB.Where("event_name = ? AND ingest_ts < ?", eventName, time.Now().Add(-retention)).Delete(&model.Event{})
		if result.Error != nil {
			return deleted, result.Error
		}
		deleted += result.RowsAffected
	}
	return deleted, nil
}
