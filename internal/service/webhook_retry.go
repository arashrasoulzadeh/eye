package service

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

func randomDeadLetterID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// DispatchWithRetry calls client.PostJSON(url, payload), retrying up to
// maxAttempts times on error. backoff is called once between each pair of
// attempts (so maxAttempts attempts means maxAttempts-1 backoff calls) — it
// takes the attempt number just completed, letting callers sleep a real
// delay in production while tests pass a no-op or recording function to
// stay instant and deterministic. If every attempt fails, the delivery is
// persisted to WebhookDeadLetter instead of being silently dropped, and the
// final error is returned so the caller can log it.
func dispatchWithRetry(db *gorm.DB, client WebhookClient, alertRuleID, url string, payload map[string]any, maxAttempts int, backoff func(attempt int)) (*model.WebhookDeadLetter, error) {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		lastErr = client.PostJSON(url, payload)
		if lastErr == nil {
			return nil, nil
		}
		if attempt < maxAttempts {
			backoff(attempt)
		}
	}

	body, _ := json.Marshal(payload)
	dl := &model.WebhookDeadLetter{
		ID:          randomDeadLetterID(),
		AlertRuleID: alertRuleID,
		URL:         url,
		Payload:     string(body),
		LastError:   lastErr.Error(),
		Attempts:    maxAttempts,
		FailedAt:    time.Now().Unix(),
	}
	_ = db.Create(dl).Error
	return dl, lastErr
}

func DispatchWithRetry(db *gorm.DB, client WebhookClient, alertRuleID, url string, payload map[string]any, maxAttempts int, backoff func(attempt int)) error {
	_, err := dispatchWithRetry(db, client, alertRuleID, url, payload, maxAttempts, backoff)
	return err
}

// DispatchWithRetryAndNotify behaves like DispatchWithRetry and additionally
// sends a compact operator notification after a delivery is persisted as a
// dead letter. Notification failures are deliberately ignored: the original
// dead letter is already durable and must not be lost or retried recursively.
func DispatchWithRetryAndNotify(db *gorm.DB, client WebhookClient, notifyURL, alertRuleID, url string, payload map[string]any, maxAttempts int, backoff func(attempt int)) error {
	dl, err := dispatchWithRetry(db, client, alertRuleID, url, payload, maxAttempts, backoff)
	if dl != nil && strings.TrimSpace(notifyURL) != "" {
		_ = client.PostJSON(notifyURL, map[string]any{
			"type":          "webhook_dead_letter",
			"id":            dl.ID,
			"alert_rule_id": dl.AlertRuleID,
			"url":           dl.URL,
			"last_error":    dl.LastError,
			"attempts":      dl.Attempts,
			"failed_at":     dl.FailedAt,
		})
	}
	return err
}

// WebhookDeadLetterService lists exhausted webhook deliveries so an operator
// can inspect and, if useful, manually re-fire them.
type WebhookDeadLetterService struct {
	DB          *gorm.DB
	EmailClient WebhookClient
}

func (s *WebhookDeadLetterService) Replay(id string) error {
	var dl model.WebhookDeadLetter
	if err := s.DB.First(&dl, "id = ?", id).Error; err != nil {
		return err
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(dl.Payload), &payload); err != nil {
		return err
	}
	var client WebhookClient = &HTTPWebhookClient{Client: &http.Client{Timeout: 10 * time.Second}}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(dl.URL)), "mailto:") {
		if s.EmailClient == nil {
			return fmt.Errorf("SMTP email delivery is not configured")
		}
		client = s.EmailClient
	}
	if err := client.PostJSON(dl.URL, payload); err != nil {
		return err
	}
	return s.DB.Delete(&dl).Error
}

func (s *WebhookDeadLetterService) List(limit int) ([]model.WebhookDeadLetter, error) {
	return s.ListFiltered(limit, "", "desc")
}

func (s *WebhookDeadLetterService) ListFiltered(limit int, filter, direction string) ([]model.WebhookDeadLetter, error) {
	list, _, err := s.ListFilteredPage(limit, 0, filter, direction)
	return list, err
}

func (s *WebhookDeadLetterService) ListFilteredPage(limit, offset int, filter, direction string) ([]model.WebhookDeadLetter, int64, error) {
	var list []model.WebhookDeadLetter
	if limit <= 0 {
		limit = 100
	}
	order := "failed_at desc"
	if strings.EqualFold(direction, "asc") {
		order = "failed_at asc"
	}
	q := s.DB.Order(order).Limit(limit)
	filter = strings.TrimSpace(filter)
	var total int64
	countQuery := s.DB.Model(&model.WebhookDeadLetter{})
	if filter != "" {
		like := "%" + filter + "%"
		countQuery = countQuery.Where("url LIKE ? OR last_error LIKE ? OR id LIKE ?", like, like, like)
		q = q.Where("url LIKE ? OR last_error LIKE ? OR id LIKE ?", like, like, like)
	}
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if offset < 0 {
		offset = 0
	}
	if err := q.Offset(offset).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (s *WebhookDeadLetterService) Delete(id string) error {
	return s.DB.Delete(&model.WebhookDeadLetter{}, "id = ?", id).Error
}
