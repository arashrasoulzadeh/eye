package model

import "time"

type Tenant struct {
	ID              string `gorm:"primaryKey"`
	Name            string
	APIKey          string `json:"-"`
	APIKeyExpiresAt *time.Time
	APIKeyRevokedAt *time.Time
	// Tier picks the tenant's ingest rate limit (see service.TierRates /
	// service.TenantRateLimiter). Empty means "free", the lowest tier, so
	// existing rows created before this field existed behave unchanged.
	Tier string
	// Monthly limits are zero when unlimited. They are enforced by the usage
	// quota service, allowing existing tenants to keep their current behavior.
	MonthlyEventLimit   int64
	MonthlyStorageLimit int64
	CreatedAt           time.Time
}

// FeatureFlag is a per-tenant boolean toggle, looked up by (TenantID, Key).
// Nothing in this codebase gates behavior on one yet — the deliverable is
// the capability to define and check flags per tenant, via
// service.FeatureFlagService.
type FeatureFlag struct {
	ID        string `gorm:"primaryKey"`
	TenantID  string `gorm:"index:idx_flag_tenant_key,unique"`
	Key       string `gorm:"index:idx_flag_tenant_key,unique"`
	Enabled   bool
	CreatedAt int64
	UpdatedAt int64
}

type Session struct {
	IntelligenceTags     []string `gorm:"-" json:"intelligence_tags,omitempty"`
	UserIntelligenceTags []string `gorm:"-" json:"user_intelligence_tags,omitempty"`
	ID                   string   `gorm:"primaryKey"`
	TenantID             string   `gorm:"index"`
	UserID               string   `gorm:"index"`
	StartedAt            time.Time
	LastSeen             time.Time
	EventCount           int64
	// UserAgent and IP are captured server-side from the request itself
	// (not trusted from the client body), so every SDK gets this for free
	// without needing to compute or send it.
	UserAgent string
	IP        string
	Country   string
	Region    string
	City      string
	Latitude  float64
	Longitude float64
	Timezone  string
	// DeviceInfo is a JSON blob of whatever structured client-side fields
	// the caller supplied (screen/viewport size, language, timezone, OS,
	// etc.) — only things the server genuinely can't derive from the
	// request itself. Opaque to the schema since its shape legitimately
	// differs per platform (browser vs. a Go server process).
	DeviceInfo string
}

// UserIntelligence is the durable, explainable feature/prediction snapshot for
// one tenant-scoped IP + user-agent fingerprint. ML jobs can replace the
// scores later without changing the API contract.
type UserIntelligence struct {
	ID                   string `gorm:"primaryKey"`
	TenantID             string `gorm:"index"`
	Fingerprint          string `gorm:"index"`
	UserID               string `gorm:"index"`
	IP                   string
	UserAgent            string
	Tags                 string
	Scores               string
	Features             string
	AnomalyScore         float64
	PredictedNextEvent   string
	PredictedEventsToday int64
	Confidence           float64
	ComputedAt           time.Time
}

type UserIntelligenceLabel struct {
	ID          string `gorm:"primaryKey"`
	TenantID    string `gorm:"index"`
	Fingerprint string `gorm:"index"`
	Label       string `gorm:"index"`
	Source      string
	Decision    string `gorm:"index"` // accepted, denied; empty means legacy accepted
	CreatedAt   time.Time
}

type IntelligenceTrainingRun struct {
	ID        string `gorm:"primaryKey"`
	TenantID  string `gorm:"index"`
	Label     string
	Examples  int
	Positive  int
	Negative  int
	Status    string
	Metrics   string
	CreatedAt time.Time
}

// IntelligencePipelineRun records the lifecycle of an operator-triggered
// end-to-end intelligence run so the admin can observe it after the request
// returns and recover from failures without guessing.
type IntelligencePipelineRun struct {
	ID         string `gorm:"primaryKey"`
	TenantID   string `gorm:"index"`
	Status     string `gorm:"index"` // queued, running, completed, failed
	Progress   int
	Stage      string
	Error      string
	StartedAt  time.Time
	FinishedAt *time.Time
	CreatedAt  time.Time
}

type IntelligenceModel struct {
	ID         string `gorm:"primaryKey"`
	TenantID   string `gorm:"index"`
	Label      string `gorm:"index"`
	Version    int
	Algorithm  string
	Parameters string
	Metrics    string
	Status     string `gorm:"index"` // candidate, promoted, rolled_back
	PromotedAt *time.Time
	ParentID   string
	CreatedAt  time.Time
}

type IntelligenceEvaluation struct {
	ID               string `gorm:"primaryKey"`
	TenantID         string `gorm:"index"`
	Label            string `gorm:"index"`
	ModelVersion     int
	Accuracy         float64
	Precision        float64
	Recall           float64
	F1               float64
	BrierScore       float64
	CalibrationError float64
	DriftScore       float64
	Status           string
	Details          string
	CreatedAt        time.Time
}

type IntelligenceDataQuality struct {
	ID              string `gorm:"primaryKey"`
	TenantID        string `gorm:"index"`
	Profiles        int
	Events          int
	Sessions        int
	MissingIdentity int
	MissingFeatures int
	DuplicateUsers  int
	CoverageScore   float64
	Status          string
	Details         string
	CreatedAt       time.Time
}

type IntelligenceAlert struct {
	ID         string `gorm:"primaryKey"`
	TenantID   string `gorm:"index"`
	Label      string `gorm:"index"`
	Kind       string `gorm:"index"`
	Severity   string
	Status     string `gorm:"index"` // open, resolved
	Message    string
	CreatedAt  time.Time
	ResolvedAt *time.Time
}

type Event struct {
	// LiveSequence is assigned by the durable drain transaction using the
	// committed session count. Zero denotes a legacy/unsequenced event.
	LiveSequence int64 `gorm:"not null;default:0" json:"-"`
	IntelligenceTags []string `gorm:"-" json:"intelligence_tags,omitempty"`
	EventID          string   `gorm:"primaryKey"`
	ContentHash      string   `gorm:"index"`
	EventVersion     int
	SessionID        string `gorm:"index"`
	TenantID         string `gorm:"index"`
	UserID           string `gorm:"index"`
	EventName        string
	ClientTS         int64
	IngestTS         time.Time
	Payload          string // JSON
	Dims             string // JSON
	Source           string
	IsAggregated     bool
	AggregationID    string
	ExperimentID     string
	Variant          string
}

// EventBucket stores durable time-series counts for fast analytics reads.
type EventBucket struct {
	TenantID    string `gorm:"primaryKey;index"`
	EventName   string `gorm:"primaryKey;index"`
	Bucket      string `gorm:"primaryKey"`
	BucketStart int64  `gorm:"primaryKey;index"`
	Count       int64
	UpdatedAt   time.Time
}

// IngestReceipt preserves queue admission identity after a pending row is
// consumed. Payloads are deliberately not retained; tenant and session IDs support erasure.
type IngestReceipt struct {
	EventID string `gorm:"primaryKey"`
	TenantID string `gorm:"index"`
	SessionID string `gorm:"index:idx_ingest_receipt_session"`
	ContentHash *string `gorm:"uniqueIndex"`
	AcceptedAt time.Time
}

// LiveCacheRevision is a singleton, payload-free invalidation token.
// Every committed erasure replaces the token in the same transaction.
type LiveCacheRevision struct {
	ID int `gorm:"primaryKey;autoIncrement:false"`
	Revision string
}

type PendingStreamEvent struct {
	// Nullable for queues written before indexed quota accounting.
	// These are admission-time facts, not values supplied by the client.
	QuotaTenantID *string `gorm:"index:idx_pending_quota_tenant_month,priority:1"`
	QuotaMonth *int64 `gorm:"index:idx_pending_quota_tenant_month,priority:2"`
	QuotaBytes *int64
	EventID       string `gorm:"primaryKey"`
	Payload       string
	CreatedAt     time.Time `gorm:"index"`
	ContentHash   *string   `gorm:"uniqueIndex"`
	SkipAggregate bool
	DecodeError   *string
}

type Aggregation struct {
	ID          string `gorm:"primaryKey"`
	TenantID    string
	Name        string
	Rule        string // JSON
	OutputEvent string
	Threshold   int
	Window      string
	Enabled     bool
	CreatedAt   int64
	UpdatedAt   int64
}

// AggregateCount is a materialized, incrementally-maintained count of
// events per (tenant, event_name, dims) combination, kept up to date by the
// Phase 7 stream pipeline's consumer as events flow through — a real-time
// read model separate from scanning raw events.
type AggregateCount struct {
	TenantID  string `gorm:"primaryKey"`
	EventName string `gorm:"primaryKey"`
	DimsKey   string `gorm:"primaryKey"`
	Count     int64
	UpdatedAt int64
}

type Schema struct {
	ID         string `gorm:"primaryKey"`
	TenantID   string `gorm:"index"`
	Name       string `gorm:"index"`
	Version    int
	Definition string // JSON schema
	CreatedAt  int64
}

// Cohort defines a rule-based segment: sessions that triggered EventName at
// least MinCount times belong to it. Membership is materialized separately
// (see service.CohortService) rather than computed on every read.
type Cohort struct {
	ID        string `gorm:"primaryKey"`
	TenantID  string `gorm:"index"`
	Name      string
	EventName string
	MinCount  int
	RuleJSON  string `gorm:"not null;default:''"` // Empty for legacy single-event cohorts; versioned JSON otherwise.
	CreatedAt int64
	UpdatedAt int64
}

// CohortMembership is one (cohort, session) pairing produced by the most
// recent materialization run. Materialize() replaces a cohort's rows
// wholesale rather than diffing, so membership always reflects a single
// point-in-time computation.
type CohortMembership struct {
	CohortID   string `gorm:"primaryKey"`
	SessionID  string `gorm:"primaryKey"`
	ComputedAt int64
}

type Experiment struct {
	ID        string `gorm:"primaryKey"`
	TenantID  string
	Name      string
	Variants  string // JSON array
	Traffic   int
	Enabled   bool
	CreatedAt int64
}

// ExperimentAssignment is the sticky (experiment, session) -> variant pairing
// produced the first time a session is assigned a variant. Looked up again on
// every later call for that session so the assignment never changes.
type ExperimentAssignment struct {
	ExperimentID string `gorm:"primaryKey"`
	SessionID    string `gorm:"primaryKey"`
	Variant      string
	AssignedAt   int64
}

// AlertRule is a per-tenant threshold rule: when the materialized,
// cumulative count for (TenantID, EventName, DimsKey) — see AggregateCount —
// reaches Threshold, the evaluation job (see service.RunAlertJob) fires
// WebhookURL. DimsKey empty means "any dims" and is matched against the sum
// of all AggregateCount rows for EventName regardless of dims. There is no
// time-windowing here: AggregateCount is a running lifetime total, not a
// per-window one, so "Window" is deliberately not a field on this rule.
type AlertRule struct {
	ID             string `gorm:"primaryKey"`
	TenantID       string `gorm:"index"`
	EventName      string
	DimsKey        string
	Metric         string // currently only "count" is supported
	Threshold      int64
	WindowSeconds  int64 // used by absence rules; zero means the service default
	WebhookURL     string
	Destination    string // webhook, slack, pagerduty, or email (HTTP gateway)
	Enabled        bool
	LastFiredAt    int64 // 0 if never fired; used to avoid re-firing every tick while still above threshold
	LastFiredCount int64 // the count value at the time of the last fire, so a rule only re-fires once the count has grown
	CreatedAt      int64
	UpdatedAt      int64
}

// RuntimeSettings is a singleton row (ID is always 1) holding
// admin-editable, live-updatable backend settings: retention and the
// ingest rate limit. Unlike internal/config.Config (env-file values read
// once at process startup), a change here takes effect immediately for
// the retention job (next tick) and the ingest rate limiter (next
// request) — see service.SettingsService.
type RuntimeSettings struct {
	ID                 uint `gorm:"primaryKey"`
	RetentionHours     int
	RateLimitPerSecond int
	UpdatedAt          int64
}

// WebhookDeadLetter is a webhook delivery that exhausted its retries without
// a successful response, persisted instead of being silently dropped (see
// service.DispatchWithRetry / RunAlertJob).
type WebhookDeadLetter struct {
	ID          string `gorm:"primaryKey"`
	AlertRuleID string `gorm:"index"`
	URL         string
	Payload     string // JSON
	LastError   string
	Attempts    int
	FailedAt    int64
}

// AuditLog is one admin-auth-gated mutating request, written by the audit
// middleware (see handler.AuditLog) after the request completes. This
// project has a single shared admin API key with no per-user identity, so
// ActorKey is always the fixed label "admin" — there is no way to
// distinguish which human used the key.
type AuditLog struct {
	ID          string `gorm:"primaryKey"`
	Action      string // HTTP method, e.g. "POST"
	Resource    string // request path, e.g. "/tenants/abc123"
	ActorKey    string // always "admin" — see doc comment above
	StatusCode  int
	BodySnippet string // first ~256 bytes of the request body, best-effort
	CreatedAt   int64
}

// AdminUser is the durable identity/role record used by the multi-user admin workspace.
// Authentication remains delegated to the configured OIDC/admin gateway; this table
// stores authorization and lifecycle state without persisting passwords or plaintext invitation tokens.
type AdminUser struct {
	ID              string `gorm:"primaryKey" json:"id"`
	Email           string `gorm:"uniqueIndex" json:"email"`
	Name            string `json:"name"`
	Role            string `json:"role"`   // owner, admin, analyst, viewer
	Status          string `json:"status"` // active, invited, suspended
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
	InviteTokenHash string `json:"-"`
	InviteExpiresAt int64  `json:"invite_expires_at,omitempty"`
}

// AdminTeam groups workspace users and allows roles to be scoped to a team.
type AdminTeam struct {
	ID        string `gorm:"primaryKey" json:"id"`
	Name      string `gorm:"uniqueIndex" json:"name"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// AdminTeamMember is the durable team membership and scoped role assignment.
type AdminTeamMember struct {
	TeamID    string `gorm:"primaryKey" json:"team_id"`
	UserID    string `gorm:"primaryKey" json:"user_id"`
	Role      string `json:"role"`
	CreatedAt int64  `json:"created_at"`
}

// AdminSession is a revocable, expiring session token. Only its hash is stored.
type AdminSession struct {
	ID        string `gorm:"primaryKey" json:"id"`
	TokenHash string `gorm:"uniqueIndex" json:"-"`
	UserID    string `json:"user_id"`
	Email     string `json:"email"`
	ExpiresAt int64  `json:"expires_at"`
	RevokedAt int64  `json:"revoked_at,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// DashboardCache holds pre-computed dashboard metrics, refreshed by a
// background job on a configurable interval. The dashboard UI reads from
// this table instead of querying the database directly.
type DashboardCache struct {
	ID             uint    `gorm:"primaryKey"` // always 1
	Events         int64   `json:"events"`
	Sessions       int64   `json:"sessions"`
	Tenants        int64   `json:"tenants"`
	Users          int64   `json:"users"`
	OnlineUsers    int64   `json:"online_users"`
	RetentionRate  float64 `json:"retention_rate"`
	EventsByHour   string  `json:"events_by_hour"`   // JSON: [{"label":"00:00","value":10},...]
	EventsByTenant string  `json:"events_by_tenant"` // JSON: [{"label":"acme","value":100},...]
	UpdatedAt      int64   `json:"updated_at"`
}

// Question is a saved, tenant-scoped event-count graph definition.
type Question struct {
	ID           string `gorm:"primaryKey"`
	TenantID     string `gorm:"index"`
	Name         string
	EventName    string
	EventNames   string // comma-separated event names
	MatchMode    string // any or all
	ChartType    string
	RangeMode    string // relative or absolute
	RelativeDays int
	FromTS       int64
	ToTS         int64
	CreatedAt    int64
	UpdatedAt    int64
}

// AnalyticsView stores a shareable analytics query configuration.
type AnalyticsView struct {
	ID        string `gorm:"primaryKey" json:"id"`
	TenantID  string `gorm:"index" json:"tenant_id"`
	Name      string `json:"name"`
	Query     string `json:"query"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// PinnedFunnel stores the ordered funnel shown on a tenant's dashboard.
type PinnedFunnel struct {
	TenantID string   `gorm:"primaryKey" json:"-"`
	Name     string   `json:"name"`
	Steps    []string `gorm:"serializer:json" json:"steps"`
	Tenant   Tenant   `gorm:"foreignKey:TenantID;constraint:OnDelete:CASCADE" json:"-"`
}

// DashboardLayouts stores the shared workspace dashboard configuration.
type DashboardLayouts struct {
	ID int `gorm:"primaryKey;autoIncrement:false"`
	Revision int64
	Document string `gorm:"type:text;not null"`
}
