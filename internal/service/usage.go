package service

import (
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

// UsageSnapshot describes a tenant's event and approximate payload usage for a
// calendar month. Storage is intentionally approximate: it sums the persisted
// JSON column lengths and is stable across SQLite and PostgreSQL.
type UsageSnapshot struct {
	TenantID     string `json:"tenant_id"`
	PeriodStart  int64  `json:"period_start"`
	PeriodEnd    int64  `json:"period_end"`
	EventCount   int64  `json:"event_count"`
	PayloadBytes int64  `json:"payload_bytes"`
	StorageBytes int64  `json:"storage_bytes"`
}

type UsageService struct{ DB *gorm.DB }

// QuotaLimiter checks a tenant's current calendar-month usage before an event
// is persisted. Implementations must treat zero limits as unlimited.
type QuotaLimiter interface {
	Allow(tenantID string, additionalStorage int64) bool
}

type TenantQuotaLimiter struct{ DB *gorm.DB }

func (l *TenantQuotaLimiter) Allow(tenantID string, additionalStorage int64) bool {
	var tenant model.Tenant
	if l.DB.Select("id", "tier", "monthly_event_limit", "monthly_storage_limit").First(&tenant, "id = ?", tenantID).Error != nil {
		return false
	}
	usage, err := (&UsageService{DB: l.DB}).Current(tenantID, time.Now())
	if err != nil {
		return false
	}
	return (&UsageService{}).Check(usage, tenant.MonthlyEventLimit, tenant.MonthlyStorageLimit, additionalStorage).Allowed
}

type QuotaDecision struct {
	Allowed      bool  `json:"allowed"`
	EventLimit   int64 `json:"event_limit"`
	StorageLimit int64 `json:"storage_limit"`
	EventUsage   int64 `json:"event_usage"`
	StorageUsage int64 `json:"storage_usage"`
}

func (s *UsageService) Check(snapshot UsageSnapshot, eventLimit, storageLimit, additionalStorage int64) QuotaDecision {
	return QuotaDecision{
		Allowed:      (eventLimit <= 0 || snapshot.EventCount+1 <= eventLimit) && (storageLimit <= 0 || snapshot.StorageBytes+additionalStorage <= storageLimit),
		EventLimit:   eventLimit,
		StorageLimit: storageLimit,
		EventUsage:   snapshot.EventCount,
		StorageUsage: snapshot.StorageBytes,
	}
}

func (s *UsageService) Current(tenantID string, now time.Time) (UsageSnapshot, error) {
	start := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	var row struct {
		EventCount   int64
		PayloadBytes int64
		DimsBytes    int64
	}
	query := s.DB.Model(&model.Event{}).
		Select("count(*) as event_count, coalesce(sum("+payloadByteLengthSQL(s.DB,"payload")+"), 0) as payload_bytes, coalesce(sum("+payloadByteLengthSQL(s.DB,"dims")+"), 0) as dims_bytes").
		Where("tenant_id = ? AND ingest_ts >= ? AND ingest_ts < ?", tenantID, start, end).
		Scan(&row)
	if query.Error != nil {
		return UsageSnapshot{}, query.Error
	}
	return UsageSnapshot{TenantID: tenantID, PeriodStart: start.Unix(), PeriodEnd: end.Unix(), EventCount: row.EventCount, PayloadBytes: row.PayloadBytes, StorageBytes: row.PayloadBytes + row.DimsBytes}, nil
}
