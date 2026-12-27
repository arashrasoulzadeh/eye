package service

import (
	"context"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCohortPreviewCountRange(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Event{}); err != nil {
		t.Fatal(err)
	}
	for i, session := range []string{"s1", "s2", "s2", "s3", "s3", "s3"} {
		event := model.Event{EventID: string(rune('a' + i)), TenantID: "t", EventName: "click", SessionID: session, ClientTS: 100}
		if err = db.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
	}
	q := QueryService{DB: db}
	max := 2
	n, err := q.PreviewCohort(context.Background(), "t", 0, 200, "all", []CohortCondition{{Event: "click", MinCount: 1, MaxCount: &max}})
	if err != nil || n != 2 {
		t.Fatalf("count=%d err=%v", n, err)
	}
	max = 0
	if _, err = q.PreviewCohort(context.Background(), "t", 0, 200, "all", []CohortCondition{{Event: "click", MinCount: 1, MaxCount: &max}}); err == nil {
		t.Fatal("accepted invalid range")
	}
}
