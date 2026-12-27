package service

import (
	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

func TestTeamsWorkflowAlert(t *testing.T) {
	dest, err := normalizeAlertDestination(" Teams ")
	if err != nil || dest != "teams" {
		t.Fatalf("destination=%q err=%v", dest, err)
	}
	if validateAlertDestinationURL("http://example.test/hook", dest) == nil {
		t.Fatal("Teams requires HTTPS")
	}
	if err := validateAlertDestinationURL("https://example.test/hook", dest); err != nil {
		t.Fatal(err)
	}
	payload := alertDeliveryPayload(dest, map[string]any{"tenant_id": "a", "event_name": "purchase", "count": 42})
	attachments, ok := payload["attachments"].([]any)
	if payload["type"] != "message" || !ok || len(attachments) != 1 {
		t.Fatalf("invalid message: %#v", payload)
	}
	attachment := attachments[0].(map[string]any)
	if attachment["contentType"] != "application/vnd.microsoft.card.adaptive" {
		t.Fatalf("invalid attachment: %#v", attachment)
	}
}

func TestAlertTestDeliveryDoesNotChangeRuleState(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.AlertRule{}); err != nil {
		t.Fatal(err)
	}
	svc := AlertService{DB: db}
	rule, err := svc.CreateWithWindowAndDestination("t", "click", "", "count", 10, 0, "https://example.test/hook", "teams")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := &fakeWebhookClient{fn: func(url string, payload map[string]any) error {
		calls++
		if url != rule.WebhookURL || payload["type"] != "message" {
			t.Fatal("incorrect test delivery")
		}
		return nil
	}}
	if err := svc.TestDelivery(rule.ID, client); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.Get(rule.ID)
	if err != nil || calls != 1 || saved.LastFiredAt != 0 || saved.LastFiredCount != 0 {
		t.Fatal("test changed rule state")
	}
}
