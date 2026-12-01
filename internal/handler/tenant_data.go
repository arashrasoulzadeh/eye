package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/gorm"
)

// TenantDataHandler permanently removes tenant-owned analytics data. The
// explicit confirm=true guard prevents accidental destructive requests.
type TenantDataHandler struct {
	DB *gorm.DB
	Sessions *service.LiveSessionHub
}

func (h *TenantDataHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Query().Get("confirm") != "true" {
		http.Error(w, "confirm=true is required", http.StatusBadRequest)
		return
	}
	tenantID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/tenants/data/"), "/")
	if tenantID == "" {
		http.Error(w, "tenant id required", http.StatusBadRequest)
		return
	}
	result, err := service.EraseTenantAnalyticsWithHub(r.Context(), h.DB, tenantID, h.Sessions)
	if err != nil {
		if errors.Is(err, service.ErrTenantDataNotFound) {
			http.Error(w, "tenant not found", http.StatusNotFound)
		} else {
			http.Error(w, "tenant data deletion failed", http.StatusInternalServerError)
		}
		return
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tenant_id": tenantID, "deleted": result})
}
