package handler

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DashboardLayoutsHandler struct{ DB *gorm.DB }

type dashboardWidget struct {
	ID      string                 `json:"id"`
	Type    string                 `json:"type"`
	Size    string                 `json:"size"`
	Title   string                 `json:"title,omitempty"`
	Columns int                    `json:"columns,omitempty"`
	GridX   int                    `json:"gridX,omitempty"`
	GridY   int                    `json:"gridY,omitempty"`
	Rows    int                    `json:"rows,omitempty"`
	Config  *dashboardWidgetConfig `json:"config,omitempty"`
}

var dashboardColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type dashboardTimeRange struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type dashboardWidgetConfig struct {
	TimeRange     *dashboardTimeRange `json:"timeRange,omitempty"`
	Visualization string              `json:"visualization"`
	SQL           string              `json:"sql"`
	X             int                 `json:"x"`
	Y             int                 `json:"y"`
	Height        int                 `json:"height,omitempty"`
	Color         string              `json:"color,omitempty"`
}
type dashboardLayout struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Widgets []dashboardWidget `json:"widgets"`
}
type dashboardDocument struct {
	Revision   int64             `json:"revision"`
	Dashboards []dashboardLayout `json:"dashboards"`
}

func validDashboardDocument(doc dashboardDocument) bool {
	if doc.Revision < 0 || doc.Revision == math.MaxInt64 || len(doc.Dashboards) == 0 || len(doc.Dashboards) > 20 {
		return false
	}
	types := map[string]bool{"events": true, "sessions": true, "users": true, "online": true, "retention": true, "trend": true, "tenants": true, "top_events": true, "funnel": true, "technical": true, "custom": true}
	validText := func(s string, max int) bool {
		return strings.TrimSpace(s) == s && s != "" && utf8.RuneCountInString(s) <= max
	}
	ids := map[string]bool{}
	for _, board := range doc.Dashboards {
		if !validText(board.ID, 80) || ids[board.ID] || !validText(board.Name, 80) || board.Widgets == nil || len(board.Widgets) > 30 {
			return false
		}
		ids[board.ID] = true
		widgets := map[string]bool{}
		for _, widget := range board.Widgets {
			if !validText(widget.ID, 80) || widgets[widget.ID] || !types[widget.Type] || (widget.Size != "small" && widget.Size != "wide" && widget.Size != "full") || (widget.Title != "" && !validText(widget.Title, 80)) {
				return false
			}
			if widget.Columns < 0 || widget.Columns > 12 || widget.GridX < 0 || widget.GridY < 0 || widget.GridY > 360 || widget.Rows < 0 || (widget.Rows != 0 && (widget.Rows < 2 || widget.Rows > 12 || widget.Columns < 1 || widget.GridX+widget.Columns > 12)) || (widget.Rows == 0 && (widget.GridX != 0 || widget.GridY != 0)) {
				return false
			}
			if widget.Type == "custom" {
				c := widget.Config
				if c != nil && c.TimeRange != nil && (c.TimeRange.From <= 0 || c.TimeRange.To <= c.TimeRange.From || c.TimeRange.To > 8640000000000000) {
					return false
				}
				if c == nil || len(strings.Fields(c.SQL)) == 0 || !map[string]bool{"metric": true, "line": true, "bar": true, "pie": true, "table": true}[c.Visualization] ||
					len(c.SQL) > 16000 || !strings.EqualFold(strings.Fields(c.SQL)[0], "SELECT") ||
					(c.Color != "" && !dashboardColorPattern.MatchString(c.Color)) || c.X < 0 || c.X > 99 || c.Y < 0 || c.Y > 99 || (c.Height != 0 && (c.Height < 160 || c.Height > 640)) {
					return false
				}
			} else if widget.Config != nil {
				return false
			}
			widgets[widget.ID] = true
		}
	}
	return true
}

func (h *DashboardLayoutsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	db := h.DB.WithContext(r.Context())
	switch r.Method {
	case http.MethodGet:
		var row model.DashboardLayouts
		err := db.First(&row, 1).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = json.NewEncoder(w).Encode(dashboardDocument{Dashboards: []dashboardLayout{}})
			return
		}
		if err != nil {
			http.Error(w, "could not load dashboards", 500)
			return
		}
		_, _ = w.Write([]byte(row.Document))
	case http.MethodPut:
		var doc dashboardDocument
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&doc); err != nil || !validDashboardDocument(doc) {
			http.Error(w, "invalid dashboard layout", 400)
			return
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			http.Error(w, "invalid dashboard layout", http.StatusBadRequest)
			return
		}
		revision := doc.Revision
		doc.Revision++
		data, err := json.Marshal(doc)
		if err != nil {
			http.Error(w, "could not encode dashboards", 500)
			return
		}
		if revision == 0 {
			result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.DashboardLayouts{ID: 1, Revision: 1, Document: string(data)})
			if result.Error != nil {
				http.Error(w, "could not save dashboards", 500)
				return
			}
			if result.RowsAffected == 0 {
				http.Error(w, "dashboard revision conflict", 409)
				return
			}
		} else {
			result := db.Model(&model.DashboardLayouts{}).Where("id = ? AND revision = ?", 1, revision).Updates(map[string]any{"revision": doc.Revision, "document": string(data)})
			if result.Error != nil {
				http.Error(w, "could not save dashboards", 500)
				return
			}
			if result.RowsAffected == 0 {
				http.Error(w, "dashboard revision conflict", 409)
				return
			}
		}
		_, _ = w.Write(data)
	default:
		w.Header().Set("Allow", "GET, PUT")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
