package repository

import (
	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

type Repo struct{ DB *gorm.DB }

func New(db *gorm.DB) *Repo { return &Repo{DB: db} }

// SchemaModels is the portable schema shared by migration and runtime checks.
func SchemaModels() []any {
	return []any{
		&model.Event{},
		&model.Tenant{}, &model.PinnedFunnel{}, &model.DashboardLayouts{}, &model.Session{}, &model.Schema{},
		&model.Aggregation{}, &model.Experiment{}, &model.ExperimentAssignment{}, &model.Cohort{}, &model.CohortMembership{},
		&model.AggregateCount{}, &model.AlertRule{}, &model.RuntimeSettings{},
		&model.WebhookDeadLetter{}, &model.AuditLog{}, &model.AdminUser{}, &model.FeatureFlag{}, &model.DashboardCache{}, &model.Question{},
		&model.PendingStreamEvent{}, &model.IngestReceipt{}, &model.LiveCacheRevision{}, &model.EventBucket{}, &model.CompactedEventBucket{}, &model.UserIntelligence{}, &model.UserIntelligenceLabel{}, &model.IntelligenceTrainingRun{}, &model.IntelligencePipelineRun{}, &model.IntelligenceInference{}, &model.IntelligenceInferenceRun{}, &model.GlobalIntelligenceRelease{}, &model.IntelligenceModel{}, &model.IntelligenceEvaluation{}, &model.IntelligenceDataQuality{}, &model.IntelligenceAlert{}, &model.AdminTeam{}, &model.AdminTeamMember{}, &model.AdminSession{},
	}
}

func (r *Repo) Migrate() error {
	models := SchemaModels()
	// Timescale hypertables must not be rewritten by GORM on every restart:
	// AutoMigrate attempts to alter ingest_ts and Timescale rejects that ALTER.
	// The event table is created here on first boot, then managed by the
	// Timescale feature migration thereafter.
	if r.DB.Dialector.Name() == "postgres" && r.DB.Migrator().HasTable("events") {
		models = models[1:]
	}
	if err := r.DB.AutoMigrate(models...); err != nil { return err }
	// Existing Timescale hypertables bypass GORM event AutoMigrate. This
	// additive column leaves old writers compatible (zero means unsequenced).
	if r.DB.Dialector.Name() == "postgres" {
		if err := r.DB.Exec("ALTER TABLE events ADD COLUMN IF NOT EXISTS live_sequence bigint NOT NULL DEFAULT 0").Error; err != nil { return err }
	}
	for _, statement := range []string{
		"CREATE INDEX IF NOT EXISTS idx_events_live_sequence ON events (tenant_id, session_id, live_sequence) WHERE live_sequence > 0",
		"CREATE INDEX IF NOT EXISTS idx_events_tenant_name_client_id ON events (tenant_id, event_name, client_ts, event_id)",
		"CREATE INDEX IF NOT EXISTS idx_events_tenant_client_id ON events (tenant_id, client_ts, event_id)",
		"CREATE INDEX IF NOT EXISTS idx_ingest_receipts_expiry ON ingest_receipts (accepted_at, event_id)",
		"CREATE INDEX IF NOT EXISTS idx_events_tenant_ingest ON events (tenant_id, ingest_ts DESC)",
		"CREATE INDEX IF NOT EXISTS idx_pending_quota_legacy ON pending_stream_events (event_id) WHERE quota_tenant_id IS NULL OR quota_month IS NULL OR quota_bytes IS NULL",
		"CREATE INDEX IF NOT EXISTS idx_pending_stream_ready_fifo ON pending_stream_events (created_at, event_id) WHERE decode_error IS NULL",
		"INSERT INTO ingest_receipts (event_id, content_hash, accepted_at) SELECT event_id, content_hash, created_at FROM pending_stream_events WHERE 1=1 ON CONFLICT DO NOTHING",
	} {
		if err := r.DB.Exec(statement).Error; err != nil { return err }
	}
	return nil
}

// GetSettings returns the singleton runtime-settings row, or
// gorm.ErrRecordNotFound if it has never been written (callers should fall
// back to internal/config.Config defaults in that case).
func (r *Repo) GetSettings() (*model.RuntimeSettings, error) {
	var s model.RuntimeSettings
	if err := r.DB.First(&s, "id = ?", 1).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

// UpsertSettings writes the singleton runtime-settings row (ID is forced
// to 1), creating it if absent. Uses an explicit exists-check + Create/
// Updates rather than a bare Save(), since Save() with a non-zero primary
// key issues a plain UPDATE that silently affects zero rows when the
// singleton row doesn't exist yet (the same pitfall found and fixed for
// AggregateCount's zero-value-key case in Phase 8's UpsertAggregateCount).
func (r *Repo) UpsertSettings(s *model.RuntimeSettings) error {
	s.ID = 1
	var existing model.RuntimeSettings
	err := r.DB.First(&existing, "id = ?", 1).Error
	if err == gorm.ErrRecordNotFound {
		return r.DB.Create(s).Error
	}
	if err != nil {
		return err
	}
	return r.DB.Model(&existing).Updates(map[string]any{
		"retention_hours":       s.RetentionHours,
		"rate_limit_per_second": s.RateLimitPerSecond,
		"updated_at":            s.UpdatedAt,
	}).Error
}

// GetTenant looks up a tenant by ID, used by IngestService to resolve a
// session's tenant's Tier for TenantRateLimiter.
func (r *Repo) GetTenant(id string) (*model.Tenant, error) {
	var t model.Tenant
	if err := r.DB.First(&t, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repo) CreateSession(s *model.Session) error { return r.DB.Create(s).Error }
func (r *Repo) GetSession(id string) (*model.Session, error) {
	var s model.Session
	if err := r.DB.First(&s, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &s, nil
}
func (r *Repo) UpdateSession(s *model.Session) error { return r.DB.Save(s).Error }

func (r *Repo) InsertEvent(e *model.Event) error {
	return r.DB.Create(e).Error
}
func (r *Repo) EventExists(sessionID, eventID string) bool {
	var c int64
	// EventID is the model's primary key, so deduplication must use the same
	// global identity. Checking session_id as well would let a duplicate ID
	// from another session reach the async queue and fail only at consumption.
	r.DB.Model(&model.Event{}).Where("event_id = ?", eventID).Count(&c)
	return c > 0
}

func (r *Repo) EventContentExists(contentHash string) bool {
	if contentHash == "" {
		return false
	}
	var c int64
	r.DB.Model(&model.Event{}).Where("content_hash = ?", contentHash).Count(&c)
	return c > 0
}
