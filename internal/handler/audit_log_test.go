package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAuditLogSortAllowlist(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []model.AuditLog{{ID: "a", Action: "POST", CreatedAt: 1}, {ID: "b", Action: "DELETE", CreatedAt: 2}} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := AuditLogHandler{DB: db}
	for _, tc := range []struct{ query, want string }{{"sort=action&dir=asc", "b"}, {"sort=created&dir=asc", "a"}, {"sort=bad_sql&dir=asc", "a"}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/audit-log?page=true&"+tc.query, nil))
		var page struct{ Items []model.AuditLog }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 2 || page.Items[0].ID != tc.want {
			t.Fatalf("%s: %s", tc.query, w.Body.String())
		}
	}
}
