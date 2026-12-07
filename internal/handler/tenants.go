package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type TenantsHandler struct{ Svc *service.AdminService }

func queryInt(r *http.Request, key string, fallback int) int {
	if value, err := strconv.Atoi(r.URL.Query().Get(key)); err == nil {
		return value
	}
	return fallback
}

func (h *TenantsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Creation and rotation responses must never be stored by HTTP caches.
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, "/tenants")
	path = strings.Trim(path, "/")

	if r.Method == http.MethodPost && strings.HasSuffix(path, "/rotate-key") {
		tenantID := strings.TrimSuffix(path, "/rotate-key")
		newKey, err := h.Svc.RotateKey(tenantID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				http.Error(w, "tenant not found", http.StatusNotFound)
			} else {
				http.Error(w, "key rotation failed", http.StatusInternalServerError)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"api_key": newKey})
		return
	}

	if r.Method == http.MethodPost && strings.HasSuffix(path, "/revoke-key") {
		tenantID := strings.TrimSuffix(path, "/revoke-key")
		if err := h.Svc.RevokeKey(tenantID); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if r.Method == http.MethodPut && strings.HasSuffix(path, "/tier") {
		tenantID := strings.TrimSuffix(path, "/tier")
		var b struct {
			Tier string `json:"tier"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := h.Svc.SetTier(tenantID, b.Tier); err != nil {
			status := http.StatusBadRequest
			if err == gorm.ErrRecordNotFound {
				status = http.StatusNotFound
			}
			http.Error(w, err.Error(), status)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method == http.MethodPut && strings.HasSuffix(path, "/quota") {
		tenantID := strings.TrimSuffix(path, "/quota")
		var b struct {
			EventLimit   int64 `json:"event_limit"`
			StorageLimit int64 `json:"storage_limit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := h.Svc.SetQuotas(tenantID, b.EventLimit, b.StorageLimit); err != nil {
			status := http.StatusBadRequest
			if err == gorm.ErrRecordNotFound {
				status = http.StatusNotFound
			}
			http.Error(w, err.Error(), status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.Method {
	case http.MethodGet:
		filter := r.URL.Query().Get("filter")
		list, err := h.Svc.ListTenantsQuery(filter, r.URL.Query().Get("sort"), r.URL.Query().Get("dir"), queryInt(r, "limit", 100), queryInt(r, "offset", 0))
		if err != nil { http.Error(w, "tenant lookup failed", http.StatusInternalServerError); return }
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "true" {
			total, err := h.Svc.CountTenants(filter)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"items": list, "total": total, "limit": queryInt(r, "limit", 100), "offset": queryInt(r, "offset", 0)})
			return
		}
		json.NewEncoder(w).Encode(list)
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
		var b struct{ Name, APIKey string }
		dec := json.NewDecoder(r.Body)
		err := dec.Decode(&b)
		if err == nil {
			var trailing any
			if trailingErr := dec.Decode(&trailing); trailingErr != io.EOF {
				err = trailingErr
				if err == nil { err = errors.New("trailing JSON") }
			}
		}
		if err != nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) {
				http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid tenant request", http.StatusBadRequest)
			}
			return
		}
		if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.APIKey) == "" {
			http.Error(w, "tenant name and API key required", http.StatusBadRequest)
			return
		}
		t, err := h.Svc.CreateTenant(b.Name, b.APIKey)
		if err != nil { http.Error(w, "tenant creation failed", http.StatusInternalServerError); return }
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(t)
	case http.MethodDelete:
		if path == "" {
			http.Error(w, "tenant id required", http.StatusBadRequest)
			return
		}
		if err := h.Svc.DeleteTenant(path); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(405)
	}
}
