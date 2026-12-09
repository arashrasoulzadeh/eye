package test

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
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
