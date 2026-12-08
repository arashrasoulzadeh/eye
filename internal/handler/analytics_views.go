package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

type AnalyticsViewsHandler struct{ DB *gorm.DB }

type analyticsViewInput struct {
	Name  string `json:"name"`
	Query string `json:"query"`
}

func (h *AnalyticsViewsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	const root = "/analytics/views"
	var id string
	if r.URL.Path != root && r.URL.Path != root+"/" {
		if !strings.HasPrefix(r.URL.Path, root+"/") {
			http.NotFound(w, r)
			return
		}
		id = strings.TrimPrefix(r.URL.Path, root+"/")
		if id == "" || strings.Contains(id, "/") || len(id) > 128 {
			http.NotFound(w, r)
			return
		}
	}
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	tenantID := q.Get("tenant_id")
	if parseErr != nil || len(q["tenant_id"]) != 1 || strings.TrimSpace(tenantID) == "" {
		http.Error(w, "tenant_id is required", http.StatusBadRequest)
		return
	}
	db := h.DB.WithContext(r.Context())
	writeJSON := func(value any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(value)
	}
	writeError := func(err error) {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			http.Error(w, "saved report not found", http.StatusNotFound)
			return
		}
		http.Error(w, "saved report operation failed", http.StatusInternalServerError)
	}
	if id == "" && r.Method == http.MethodGet {
		views := []model.AnalyticsView{}
		if err := db.Where("tenant_id = ?", tenantID).Order("updated_at DESC, id ASC").Find(&views).Error; err != nil {
			writeError(err)
			return
		}
		writeJSON(views)
		return
	}
	if id != "" && r.Method == http.MethodGet {
		var view model.AnalyticsView
		if err := db.Where("id = ? AND tenant_id = ?", id, tenantID).First(&view).Error; err != nil {
			writeError(err)
			return
		}
		writeJSON(view)
		return
	}
	if id != "" && r.Method == http.MethodDelete {
		result := db.Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&model.AnalyticsView{})
		if result.Error != nil {
			writeError(result.Error)
			return
		}
		if result.RowsAffected == 0 {
			writeError(gorm.ErrRecordNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !((id == "" && r.Method == http.MethodPost) || (id != "" && r.Method == http.MethodPut)) {
		if id == "" {
			w.Header().Set("Allow", "GET, POST")
		} else {
			w.Header().Set("Allow", "GET, PUT, DELETE")
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var input analyticsViewInput
	if err := dec.Decode(&input); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "saved report is too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid saved report", http.StatusBadRequest)
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		http.Error(w, "expected one JSON object", http.StatusBadRequest)
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 || strings.TrimSpace(input.Query) == "" || len(input.Query) > 32768 {
		http.Error(w, "name and query are required and must be within length limits", http.StatusBadRequest)
		return
	}
	now := time.Now().Unix()
	if r.Method == http.MethodPost {
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err != nil {
			writeError(err)
			return
		}
		view := model.AnalyticsView{ID: hex.EncodeToString(raw), TenantID: tenantID, Name: input.Name, Query: input.Query, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&view).Error; err != nil {
			writeError(err)
			return
		}
		writeJSON(view)
		return
	}
	// Update only an existing report within the selected tenant; never upsert
	// by a caller-provided ID or allow changing its owner or creation time.
	var view model.AnalyticsView
	err := db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.AnalyticsView{}).Where("id = ? AND tenant_id = ?", id, tenantID).
			Updates(map[string]any{"name": input.Name, "query": input.Query, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Where("id = ? AND tenant_id = ?", id, tenantID).First(&view).Error
	})
	if err != nil {
		writeError(err)
		return
	}
	writeJSON(view)
}
