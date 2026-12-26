package service

import (
	"context"
	"errors"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

var ErrNaturalAnalyticsInput = errors.New("unsupported analytics question or scope")

type NaturalAnalyticsRequest struct {
	TenantID string `json:"tenant_id"`
	FromTS   int64  `json:"from_ts"`
	ToTS     int64  `json:"to_ts"`
	Question string `json:"question"`
}

type NaturalAnalyticsResult struct {
	TenantID string `json:"tenant_id"`
	FromTS   int64  `json:"from_ts"`
	ToTS     int64  `json:"to_ts"`
	Kind     string `json:"kind"`
	Event    string `json:"event"`
	Count    int64  `json:"count"`
}

func parseNaturalQuestion(question string) (kind, event string, err error) {
	question = strings.TrimSpace(question)
	if len(question) > 2048 {
		return "", "", ErrNaturalAnalyticsInput
	}
	for _, all := range []struct{ question, kind string }{
		{"How many events were recorded?", "events"},
		{"How many sessions were active?", "sessions"},
		{"How many identified users were active?", "users"},
		{"چند رویداد ثبت شد؟", "events"},
		{"چند نشست فعال بود؟", "sessions"},
		{"چند کاربر دارای شناسه فعال بود؟", "users"},
	} {
		if question == all.question {
			return all.kind, "", nil
		}
	}
	for _, pattern := range []struct{ prefix, suffix, kind string }{
		{`How many events named "`, `"?`, "events"},
		{`How many sessions had "`, `"?`, "sessions"},
		{`How many identified users had "`, `"?`, "users"},
		{`چند رویداد با نام "`, `"؟`, "events"},
		{`چند نشست دارای "`, `" بود؟`, "sessions"},
		{`چند کاربر دارای شناسه رویداد "`, `" داشتند؟`, "users"},
	} {
		if !strings.HasPrefix(question, pattern.prefix) || !strings.HasSuffix(question, pattern.suffix) {
			continue
		}
		value := strings.TrimSuffix(strings.TrimPrefix(question, pattern.prefix), pattern.suffix)
		if strings.TrimSpace(value) == "" || len(value) > 1024 || strings.ContainsAny(value, "\"\r\n\x00") {
			return "", "", ErrNaturalAnalyticsInput
		}
		return pattern.kind, value, nil
	}
	return "", "", ErrNaturalAnalyticsInput
}

// AskNaturalAnalytics accepts only the documented grammar and uses parameterized,
// tenant-scoped counts. No external model, dynamic SQL, or event payload access.
func (a *AnalyticsService) AskNaturalAnalytics(ctx context.Context, req NaturalAnalyticsRequest) (NaturalAnalyticsResult, error) {
	kind, event, err := parseNaturalQuestion(req.Question)
	if err != nil || strings.TrimSpace(req.TenantID) == "" || len(req.TenantID) > 256 || req.FromTS < 0 || req.ToTS < req.FromTS || req.ToTS-req.FromTS > 31*86400000 {
		return NaturalAnalyticsResult{}, ErrNaturalAnalyticsInput
	}
	result := NaturalAnalyticsResult{TenantID: req.TenantID, FromTS: req.FromTS, ToTS: req.ToTS, Kind: kind, Event: event}
	err = a.scopedAnalyticsRead(ctx, req.TenantID, func(db *gorm.DB) error {
		q := db.Model(&model.Event{}).Where("tenant_id = ? AND client_ts >= ? AND client_ts <= ? AND is_aggregated = ?", req.TenantID, req.FromTS, req.ToTS, false)
		if event != "" {
			q = q.Where("event_name = ?", event)
		}
		if kind == "sessions" {
			q = q.Where("session_id <> ?", "").Distinct("session_id")
		}
		if kind == "users" {
			q = q.Where("user_id <> ?", "").Distinct("user_id")
		}
		return q.Count(&result.Count).Error
	})
	if err != nil {
		return NaturalAnalyticsResult{}, err
	}
	return result, nil
}
