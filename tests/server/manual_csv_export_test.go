package test

import (
	"context"
	"errors"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/gorm"
)

func TestManualCSVExportNeutralizesFormulaCells(t *testing.T) {
	db := newQueryTestDB(t)
	input := model.Event{
		EventID: "event-safe", TenantID: "t1", SessionID: " =1+1",
		EventName: "+1+2", ClientTS: 42, Payload: "@SUM(1,2)",
		Dims: "\tordinary", Source: "-1+2",
	}
	if err := db.Create(&input).Error; err != nil {
		t.Fatal(err)
	}
	h := &handler.ExportHandler{Svc: &service.QueryService{DB: db}}
	read := func(format string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/export/events?tenant_id=t1&format="+format, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d", w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("raw event export must not be cached")
		}
		return w
	}
	rows, err := csv.NewReader(strings.NewReader(read("csv").Body.String())).ReadAll()
	if err != nil || len(rows) != 2 || len(rows[1]) != 9 {
		t.Fatalf("unexpected CSV shape: %v", err)
	}
	want := map[int]string{0: "event-safe", 1: "' =1+1", 2: "t1", 3: "'+1+2", 4: "42", 6: "'@SUM(1,2)", 7: "'\tordinary", 8: "'-1+2"}
	for i, value := range want {
		if rows[1][i] != value {
			t.Errorf("column %d: got %q want %q", i, rows[1][i], value)
		}
	}
	var raw []model.Event
	if err := json.Unmarshal(read("json").Body.Bytes(), &raw); err != nil || len(raw) != 1 {
		t.Fatal("invalid JSON export")
	}
	if raw[0].SessionID != input.SessionID || raw[0].EventName != input.EventName ||
		raw[0].Payload != input.Payload || raw[0].Dims != input.Dims || raw[0].Source != input.Source {
		t.Fatal("JSON export must preserve original values")
	}
}

func TestManualExportDoesNotExposePrivateDiagnostics(t *testing.T) {
	db := newQueryTestDB(t)
	const private = "fixture-private-database-diagnostic"
	h := &handler.ExportHandler{Svc: &service.QueryService{
		DB: db,
		SetTenantContext: func(_ *gorm.DB, tenant string) error {
			if tenant != "t1" {
				t.Fatalf("unexpected tenant: %s", tenant)
			}
			return errors.New(private)
		},
	}}
	for _, format := range []string{"json", "csv"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/export/events?tenant_id=t1&format="+format, nil))
		if w.Code != http.StatusInternalServerError ||
			strings.TrimSpace(w.Body.String()) != "event export unavailable" ||
			w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("Content-Disposition") != "" {
			t.Fatalf("unexpected %s export failure: status=%d", format, w.Code)
		}
	}
}

func TestManualExportBypassesCachedEventsAndHonorsCancellation(t *testing.T) {
	db := newQueryTestDB(t)
	row := model.Event{EventID: "erased", TenantID: "t1", ClientTS: 42}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	svc := &service.QueryService{DB: db}
	h := &handler.ExportHandler{Svc: svc}
	f := service.EventFilter{TenantID: "t1"}
	if rows, err := svc.Filter(f, 100000, 0); err != nil || len(rows) != 1 {
		t.Fatalf("warm cache: %v, %d rows", err, len(rows))
	}
	if err := db.Delete(&row).Error; err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/export/events?tenant_id=t1", nil))
	var rows []model.Event
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 0 {
		t.Fatal("manual export returned stale data after deletion")
	}
	calls := 0
	svc.SetTenantContext = func(_ *gorm.DB, _ string) error {
		calls++
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/export/events?tenant_id=t1", nil).WithContext(ctx))
	if w.Code != http.StatusInternalServerError || calls != 0 || w.Header().Get("Content-Disposition") != "" {
		t.Fatalf("cancelled request returned status=%d with %d DB scope calls", w.Code, calls)
	}
}
