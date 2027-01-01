package handler

import (
	"bytes"
	"errors"
	"io"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/sessionauth"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

type SessionsHandler struct {
	AllowClient func(string) (bool, error)
	IssueLegacyClientID bool
	Intelligence     *service.UserIntelligenceService
	DB               *gorm.DB
	SetTenantContext func(*gorm.DB, string) error
	GeoIP            *service.GeoIPService
	DisableIP        bool
	DisableUserAgent bool
	DisableDeviceInfo bool
	PIIFields []string
	DetectPII bool
}

// clientIP prefers the leftmost X-Forwarded-For entry (the original client,
// for requests behind a reverse proxy) and falls back to the raw connection
// address otherwise. This is best-effort, not a security boundary — a
// client can forge X-Forwarded-For — it's only ever used for device/session
// metadata, never for auth or rate-limit decisions.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first := strings.TrimSpace(strings.Split(xff, ",")[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// readSessionMutation enforces the same bounded single-object contract for
// tenant creation, admin creation and admin metadata updates.
func readSessionMutation(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxSessionRequestBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			http.Error(w, "session body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid session request", http.StatusBadRequest)
		}
		return false
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, target) != nil {
		http.Error(w, "invalid session request", http.StatusBadRequest)
		return false
	}
	return true
}

func (h *SessionsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodPost:
		var b struct {
			TenantID string         `json:"tenant_id"`
			UserID   string         `json:"user_id"`
			Device   map[string]any `json:"device"`
		}
		if !readSessionMutation(w, r, &b) { return }
		if b.TenantID == "" {
			http.Error(w, "tenant_id required", http.StatusBadRequest)
			return
		}
		idBytes := make([]byte, 16)
		_, _ = rand.Read(idBytes)
		id := hex.EncodeToString(idBytes)
		capability := ""
		if tenant, _ := r.Context().Value(authenticatedSessionTenantKey{}).(string); tenant != "" {
			if tenant != b.TenantID {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if h.AllowClient != nil {
				allowed, err := h.AllowClient(tenant)
				if err != nil {
					http.Error(w, "session creation unavailable", http.StatusServiceUnavailable)
					return
				}
				if !allowed {
					w.Header().Set("Retry-After", "1")
					http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
					return
				}
			}
			var err error
			if !h.IssueLegacyClientID {
				capability, id, err = sessionauth.Issue()
			}
			if err != nil {
				http.Error(w, "session creation failed", http.StatusInternalServerError)
				return
			}
		}
		now := time.Now()
		deviceJSON, _ := json.Marshal(service.ApplyPIIPolicy(b.Device,h.PIIFields,h.DetectPII))
		s := &model.Session{
			ID:         id,
			TenantID:   b.TenantID,
			UserID:     service.UserIDWithPIIPolicy(b.UserID, h.PIIFields),
			StartedAt:  now,
			LastSeen:   now,
			UserAgent:  r.Header.Get("User-Agent"),
			IP:         clientIP(r),
			DeviceInfo: string(deviceJSON),
		}
		if h.DisableIP {
			s.IP = ""
		} else if h.GeoIP != nil {
			h.GeoIP.Enrich(s)
		}
		if h.DisableUserAgent { s.UserAgent = "" }
		if h.DisableDeviceInfo { s.DeviceInfo = "{}" }
		// Session metadata can appear in SQL and driver diagnostics. Do not
		// expose these on a tenant-facing write path.
		err := h.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			if h.SetTenantContext != nil {
				if err := h.SetTenantContext(tx, b.TenantID); err != nil {
					return err
				}
			}
			return tx.Create(s).Error
		})
		if err != nil {
			http.Error(w, "session creation failed", http.StatusInternalServerError)
			return
		}
		if capability != "" {
			// SDKs already treat ID as an opaque value. Never persist or log it.
			response := *s
			response.ID = capability
			json.NewEncoder(w).Encode(struct {
				model.Session
				SessionID string
			}{response, s.ID})
		} else {
			json.NewEncoder(w).Encode(s)
		}
	case http.MethodGet:
		readDB := h.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(r.Context())
		if sessionID := r.URL.Query().Get("session_id"); sessionID != "" {
			var session model.Session
			query := readDB
			if tenant := strings.TrimSpace(r.URL.Query().Get("tenant_id")); tenant != "" {
				query = query.Where("tenant_id = ?", tenant)
			}
			if err := query.First(&session, "id = ?", sessionID).Error; err != nil {
				http.Error(w, "session not found", http.StatusNotFound)
				return
			}
			rows := []model.Session{session}
			attachSessionTags(r.Context(), h.Intelligence, rows, r.URL.Query().Get("include_user_tags") == "true")
			json.NewEncoder(w).Encode(rows[0])
			return
		}
		var list []model.Session
		limit := 100
		offset := 0
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1000 {
				limit = parsed
			}
		}
		if raw := r.URL.Query().Get("offset"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
				offset = parsed
			}
		}
		query := readDB.Model(&model.Session{})
		if raw := r.URL.Query().Get("from_ts"); raw != "" {
			if value, err := strconv.ParseInt(raw, 10, 64); err == nil {
				query = query.Where("last_seen >= ?", time.UnixMilli(value))
			}
		}
		if raw := r.URL.Query().Get("to_ts"); raw != "" {
			if value, err := strconv.ParseInt(raw, 10, 64); err == nil {
				query = query.Where("last_seen <= ?", time.UnixMilli(value))
			}
		}
		if tenantID := strings.TrimSpace(r.URL.Query().Get("tenant_id")); tenantID != "" {
			query = query.Where("tenant_id = ?", tenantID)
		}
		if filter := strings.TrimSpace(r.URL.Query().Get("filter")); filter != "" {
			like := "%" + filter + "%"
			query = query.Where("id LIKE ? OR tenant_id LIKE ? OR user_agent LIKE ? OR ip LIKE ?", like, like, like, like)
		}
		if r.URL.Query().Get("profiles") == "true" {
			// A profile is the same IP and user-agent fingerprint used by the
			// Users page. Rank before pagination so a fingerprint appears once
			// and its totals include every matching session in the time range.
			type profile struct {
				model.Session
				ProfileSessions int64
				ProfileEvents int64
			}
			ranked := query.Select("sessions.*, COUNT(*) OVER (PARTITION BY ip, user_agent) AS profile_sessions, SUM(event_count) OVER (PARTITION BY ip, user_agent) AS profile_events, ROW_NUMBER() OVER (PARTITION BY ip, user_agent ORDER BY last_seen DESC, id DESC) AS profile_rank")
			profiles := readDB.Table("(?) AS ranked", ranked).Where("profile_rank = 1")
			var total int64
			var rows []profile
			if err := profiles.Count(&total).Error; err != nil {
				http.Error(w, "profile list unavailable", http.StatusInternalServerError)
				return
			}
			if err := profiles.Order("last_seen DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
				http.Error(w, "profile list unavailable", http.StatusInternalServerError)
				return
			}
			sessions := make([]model.Session, len(rows))
			for i := range rows { sessions[i] = rows[i].Session }
			attachSessionTags(r.Context(), h.Intelligence, sessions, r.URL.Query().Get("include_user_tags") == "true")
			for i := range rows { rows[i].Session = sessions[i] }
			json.NewEncoder(w).Encode(map[string]any{"items": rows, "total": total, "limit": limit, "offset": offset})
			return
		}
		var total int64
		if err := query.Count(&total).Error; err != nil {
			http.Error(w, "session list unavailable", http.StatusInternalServerError)
			return
		}
		order := "last_seen desc"
		if r.URL.Query().Get("sort") == "started" {
			order = "started_at desc"
		}
		if r.URL.Query().Get("dir") == "asc" {
			order = strings.Replace(order, " desc", " asc", 1)
		}
		if err := query.Order(order).Offset(offset).Limit(limit).Find(&list).Error; err != nil {
			http.Error(w, "session list unavailable", http.StatusInternalServerError)
			return
		}
		attachSessionTags(r.Context(), h.Intelligence, list, r.URL.Query().Get("include_user_tags") == "true")
		json.NewEncoder(w).Encode(map[string]any{"items": list, "total": total, "limit": limit, "offset": offset})
	case http.MethodPut, http.MethodPatch:
		sessionID := r.URL.Query().Get("session_id")
		if sessionID == "" {
			http.Error(w, "session_id required", http.StatusBadRequest)
			return
		}
		var b struct {
			Device    map[string]any `json:"device"`
			IP        string         `json:"ip"`
			UserAgent string         `json:"user_agent"`
		}
		if !readSessionMutation(w, r, &b) { return }
		var s model.Session
		writeDB := h.DB.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(r.Context())
		if err := writeDB.First(&s, "id = ?", sessionID).Error; err != nil {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		updates := map[string]any{"LastSeen": time.Now()}
		if service.UserIDWithPIIPolicy(s.UserID, h.PIIFields) == "" && s.UserID != "" {
			updates["UserID"] = ""
		}
		if h.DisableDeviceInfo {
			updates["DeviceInfo"] = "{}"
		} else if b.Device != nil {
			deviceJSON, _ := json.Marshal(service.ApplyPIIPolicy(b.Device,h.PIIFields,h.DetectPII))
			updates["DeviceInfo"] = string(deviceJSON)
		}
		if h.DisableIP {
			updates["IP"] = ""
			updates["Country"], updates["Region"], updates["City"] = "", "", ""
			updates["Latitude"], updates["Longitude"], updates["Timezone"] = 0.0, 0.0, ""
		} else if b.IP != "" {
			updates["IP"] = b.IP
		}
		if h.DisableUserAgent {
			updates["UserAgent"] = ""
		} else if b.UserAgent != "" {
			updates["UserAgent"] = b.UserAgent
		}
		if err := writeDB.Model(&s).Updates(updates).Error; err != nil {
			http.Error(w, "session update failed", http.StatusInternalServerError)
			return
		}
		if err := writeDB.First(&s, "id = ?", sessionID).Error; err != nil {
			http.Error(w, "session readback failed", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(s)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
