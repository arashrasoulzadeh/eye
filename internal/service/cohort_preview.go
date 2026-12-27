package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type CohortCondition struct {
	Event    string `json:"event"`
	MinCount int    `json:"min_count"`
	MaxCount *int   `json:"max_count,omitempty"`
}

// AdvancedCohortRule uses fixed inclusive Unix millisecond bounds.
type AdvancedCohortRule struct {
	Version    int               `json:"version"`
	FromTS     int64             `json:"from_ts"`
	ToTS       int64             `json:"to_ts"`
	Mode       string            `json:"mode"`
	Conditions []CohortCondition `json:"conditions"`
}

var ErrCohortPreviewInput = errors.New("invalid cohort preview scope or conditions")

func validateAdvancedCohortRule(tenant string, rule AdvancedCohortRule) error {
	if strings.TrimSpace(tenant) == "" || len(tenant) > 256 || (rule.Version != 1 && rule.Version != 2) || rule.FromTS < 0 ||
		rule.ToTS < rule.FromTS || rule.ToTS-rule.FromTS > 31*86400000 ||
		(rule.Mode != "all" && rule.Mode != "any") || len(rule.Conditions) < 1 || len(rule.Conditions) > 5 {
		return ErrCohortPreviewInput
	}
	seen := map[string]bool{}
	for _, c := range rule.Conditions {
		if (rule.Version == 1 && c.MaxCount != nil) || strings.TrimSpace(c.Event) == "" || len(c.Event) > 1024 || c.MinCount < 1 || c.MinCount > 100000 || (c.MaxCount != nil && (*c.MaxCount < c.MinCount || *c.MaxCount > 100000)) || seen[c.Event] {
			return ErrCohortPreviewInput
		}
		seen[c.Event] = true
	}
	return nil
}

// Call only after validation. The same predicate drives previews and persisted
// membership, so neither path silently changes the matching semantics.
func matchingCohortSessions(tx *gorm.DB, tenant string, rule AdvancedCohortRule) *gorm.DB {
	names := make([]string, 0, len(rule.Conditions))
	predicates := make([]string, 0, len(rule.Conditions))
	args := make([]any, 0, len(rule.Conditions)*2)
	for _, c := range rule.Conditions {
		names = append(names, c.Event)
		predicates = append(predicates, "SUM(CASE WHEN event_name = ? THEN 1 ELSE 0 END) >= ?")
		args = append(args, c.Event, c.MinCount)
		if c.MaxCount != nil {
			predicates[len(predicates)-1] = "(" + predicates[len(predicates)-1] + " AND SUM(CASE WHEN event_name = ? THEN 1 ELSE 0 END) <= ?)"
			args = append(args, c.Event, *c.MaxCount)
		}
	}
	join := " AND "
	if rule.Mode == "any" {
		join = " OR "
	}
	return tx.Model(&model.Event{}).Select("session_id").
		Where("tenant_id = ? AND client_ts >= ? AND client_ts <= ? AND is_aggregated = ? AND session_id <> ? AND event_name IN ?", tenant, rule.FromTS, rule.ToTS, false, "", names).
		Group("session_id").Having(strings.Join(predicates, join), args...)
}

// PreviewCohort counts sessions without writing membership or exposing IDs.
func (q *QueryService) PreviewCohort(ctx context.Context, tenant string, from, to int64, mode string, conditions []CohortCondition) (int64, error) {
	version := 1
	for _, condition := range conditions {
		if condition.MaxCount != nil {
			version = 2
		}
	}
	rule := AdvancedCohortRule{Version: version, FromTS: from, ToTS: to, Mode: mode, Conditions: conditions}
	if err := validateAdvancedCohortRule(tenant, rule); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case analyticsReadGate <- struct{}{}:
		defer func() { <-analyticsReadGate }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	db := q.DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	var count int64
	err := db.Transaction(func(tx *gorm.DB) error {
		if q.SetTenantContext != nil {
			if err := q.SetTenantContext(tx, tenant); err != nil {
				return err
			}
		}
		return tx.Table("(?) AS matching_sessions", matchingCohortSessions(tx, tenant, rule)).Count(&count).Error
	})
	return count, err
}
