package test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
)

func TestSessionProfilesPagination(t *testing.T) {
	db := newEventsTestDB(t)
	now := time.Now()
	for _, s := range []model.Session{
		{ID: "a", TenantID: "one", IP: "1", UserAgent: "browser", EventCount: 2, LastSeen: now},
		{ID: "b", TenantID: "one", IP: "1", UserAgent: "browser", EventCount: 3, LastSeen: now.Add(-time.Minute)},
		{ID: "c", TenantID: "one", IP: "2", UserAgent: "browser", EventCount: 1, LastSeen: now.Add(-2 * time.Minute)},
		{ID: "d", TenantID: "two", IP: "1", UserAgent: "browser", EventCount: 99, LastSeen: now},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := &handler.SessionsHandler{DB: db}
	for offset, want := range []string{"a", "c"} {
		req := httptest.NewRequest("GET", "/sessions?profiles=true&tenant_id=one&limit=1&offset="+string(rune('0'+offset)), nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		var page struct {
			Total int
			Items []struct {
				ID              string
				ProfileSessions int
				ProfileEvents   int
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != want {
			t.Fatalf("unexpected page: %+v", page)
		}
		if offset == 0 && (page.Items[0].ProfileSessions != 2 || page.Items[0].ProfileEvents != 5) {
			t.Fatalf("wrong totals: %+v", page)
		}
	}
}
