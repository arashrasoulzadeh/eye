package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAnalyticsViewsTenantIsolation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	if err := db.AutoMigrate(&model.AnalyticsView{}); err != nil { t.Fatal(err) }
	h := &AnalyticsViewsHandler{DB: db}
	mux := http.NewServeMux()
	mux.Handle("/analytics/views", h)
	mux.Handle("/analytics/views/", h)
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status { t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, status, w.Body.String()) }
		return w
	}
	root := "/analytics/views"
	payload := `{"name":"Report","query":"SELECT count(*) FROM events"}`
	w := call(http.MethodPost, root+"?tenant_id=a", payload, http.StatusOK)
	var created model.AnalyticsView
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil { t.Fatal(err) }
	if created.ID == "" || created.TenantID != "a" || created.CreatedAt == 0 { t.Fatalf("invalid created report: %+v", created) }
	item := root+"/"+created.ID
	if got := strings.TrimSpace(call(http.MethodGet, root+"?tenant_id=b", "", http.StatusOK).Body.String()); got != "[]" { t.Fatalf("unexpected tenant list: %s", got) }
	call(http.MethodPut, item+"?tenant_id=b", payload, http.StatusNotFound)
	call(http.MethodDelete, item+"?tenant_id=b", "", http.StatusNotFound)
	call(http.MethodPut, root+"/missing?tenant_id=a", payload, http.StatusNotFound)
	call(http.MethodPost, root+"?tenant_id=b", `{"id":"`+created.ID+`","name":"Hijack","query":"x"}`, http.StatusBadRequest)
	w = call(http.MethodPut, item+"?tenant_id=a", `{"name":"Renamed","query":"SELECT type FROM events"}`, http.StatusOK)
	var updated model.AnalyticsView
	if err := json.Unmarshal(w.Body.Bytes(), &updated); err != nil { t.Fatal(err) }
	if updated.ID != created.ID || updated.TenantID != created.TenantID || updated.CreatedAt != created.CreatedAt || updated.Name != "Renamed" { t.Fatalf("invalid update: %+v", updated) }
	call(http.MethodPost, root+"?tenant_id=a", `{"name":"x","query":"x"}{}`, http.StatusBadRequest)
	call(http.MethodPost, root+"?tenant_id=a", `{"name":"x","query":"`+strings.Repeat("x",70000)+`"}`, http.StatusRequestEntityTooLarge)
	call(http.MethodDelete, item+"?tenant_id=a", "", http.StatusNoContent)
	call(http.MethodDelete, item+"?tenant_id=a", "", http.StatusNotFound)
	if got := strings.TrimSpace(call(http.MethodGet, root+"?tenant_id=a", "", http.StatusOK).Body.String()); got != "[]" { t.Fatalf("unexpected remaining reports: %s", got) }
}
