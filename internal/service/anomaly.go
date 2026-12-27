package service

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

// AnomalyService periodically samples AggregateCount into MetricSample
// buckets and flags the latest bucket as anomalous via z-score against the
// rolling mean/stddev of the buckets before it. This is deliberately a
// basic, named statistical method (z-score over a rolling window), not any
// kind of learned/ML model.
type AnomalyService struct {
	DB *gorm.DB
	// WindowSize is how many prior buckets are used to compute the rolling
	// mean/stddev that the latest bucket is compared against.
	WindowSize int
	// ZThreshold is how many standard deviations above the rolling mean a
	// bucket must be to be flagged.
	ZThreshold float64
}

func NewAnomalyService(db *gorm.DB) *AnomalyService {
	return &AnomalyService{DB: db, WindowSize: 5, ZThreshold: 3.0}
}

// Sample takes one snapshot for every distinct (tenant_id, event_name) that
// has any AggregateCount rows, recording the delta since each pair's most
// recent earlier bucket (the full cumulative count on the first sample). bucket should be a
// stable, truncated timestamp (the caller's sampling tick), so repeated
// calls within the same tick are idempotent overwrites rather than
// duplicate buckets.
func (a *AnomalyService) Sample(bucket time.Time) error {
	type row struct {
		TenantID  string
		EventName string
		Total     int64
	}
	var rows []row
	if err := a.DB.Model(&model.AggregateCount{}).
		Select("tenant_id, event_name, COALESCE(SUM(count), 0) as total").
		Group("tenant_id, event_name").
		Scan(&rows).Error; err != nil {
		return err
	}
	bucketSec := bucket.Unix()
	for _, r := range rows {
		var prev MetricSample
		// Re-sampling the current bucket must retain its full delta, not
		// subtract the current bucket from itself.
		err := a.DB.Where("tenant_id = ? AND event_name = ? AND bucket < ?", r.TenantID, r.EventName, bucketSec).
			Order("bucket DESC").First(&prev).Error
		prevCumulative := int64(0)
		if err == nil {
			prevCumulative = prev.Cumulative
		} else if err != gorm.ErrRecordNotFound {
			return err
		}
		delta := r.Total - prevCumulative
		if delta < 0 {
			delta = 0
		}
		// Explicit upsert rather than Save(): a composite primary key with
		// any zero-value field (not the case here, since bucketSec/TenantID/
		// EventName are all non-zero in practice, but kept consistent with
		// UpsertAggregateCount's established pattern to avoid the same class
		// of GORM Save()-treats-zero-PK-as-new-record bug) makes Where+
		// Create/Updates the safer default for any table keyed this way.
		var existing MetricSample
		err = a.DB.Where("tenant_id = ? AND event_name = ? AND bucket = ?", r.TenantID, r.EventName, bucketSec).
			First(&existing).Error
		if err == gorm.ErrRecordNotFound {
			sample := MetricSample{TenantID: r.TenantID, EventName: r.EventName, Bucket: bucketSec, Count: delta, Cumulative: r.Total}
			if err := a.DB.Create(&sample).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := a.DB.Model(&MetricSample{}).
			Where("tenant_id = ? AND event_name = ? AND bucket = ?", r.TenantID, r.EventName, bucketSec).
			Updates(map[string]any{"count": delta, "cumulative": r.Total}).Error; err != nil {
			return err
		}
	}
	return nil
}

// CurrentAnomalies evaluates every (tenant, event_name) pair with enough
// sampled history and returns the ones whose latest bucket is currently
// flagged.
func (a *AnomalyService) CurrentAnomalies() ([]Anomaly, error) {
	if a.WindowSize < 2 {
		return []Anomaly{}, nil
	}
	type pair struct {
		TenantID  string
		EventName string
	}
	var pairs []pair
	if err := a.DB.Model(&MetricSample{}).Distinct("tenant_id", "event_name").Scan(&pairs).Error; err != nil {
		return nil, err
	}
	var out []Anomaly
	for _, p := range pairs {
		var samples []MetricSample
		if err := a.DB.Where("tenant_id = ? AND event_name = ?", p.TenantID, p.EventName).
			Order("bucket DESC").Limit(a.WindowSize + 1).Find(&samples).Error; err != nil {
			return nil, err
		}
		if finding, flagged := anomalyFromSamples(samples, a.WindowSize, a.ZThreshold); flagged {
			out = append(out, finding)
		}
	}
	attachAnomalyPeers(out)
	return out, nil
}

// CurrentAnomaliesPage returns a bounded, searchable view for admin tables.
// Detection remains centralized in CurrentAnomalies so the page cannot drift
// from the alerting path's anomaly semantics.
func (a *AnomalyService) CurrentAnomaliesPage(filter, direction string, limit, offset int) ([]Anomaly, int, error) {
	all, err := a.CurrentAnomalies()
	if err != nil {
		return nil, 0, err
	}
	needle := strings.ToLower(strings.TrimSpace(filter))
	filtered := all[:0]
	for _, item := range all {
		if needle == "" || strings.Contains(strings.ToLower(item.TenantID), needle) || strings.Contains(strings.ToLower(item.EventName), needle) {
			filtered = append(filtered, item)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		left, right := filtered[i], filtered[j]
		if left.ZScore == right.ZScore {
			if left.TenantID == right.TenantID {
				return left.EventName < right.EventName
			}
			return left.TenantID < right.TenantID
		}
		if direction == "asc" {
			return left.ZScore < right.ZScore
		}
		return left.ZScore > right.ZScore
	})
	total := len(filtered)
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []Anomaly{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return filtered[offset:end], total, nil
}

// RunAnomalySamplingJob periodically snapshots AggregateCount into
// MetricSample buckets so CurrentAnomalies has rolling history to compare
// against. Like the other Phase 6/7/8 ticker jobs, this is a polling
// snapshot, not a real-time streaming computation.
func RunAnomalySamplingJob(ctx context.Context, svc *AnomalyService, interval time.Duration, logger *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := svc.Sample(time.Now().Truncate(interval)); err != nil && logger != nil {
				logger.Error("anomaly sampling job failed", "err", err)
			}
		}
	}
}
