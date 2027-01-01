package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/metrics"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const MaxReceiptLookupBytes = 64 << 10
const maxReceiptLookupEvents = 100
const maxReceiptLookupIDBytes = 1024

// IngestReceiptLookupHandler checks only the authenticated tenant's own
// receipts for one session. It returns identity membership, not payloads,
// content hashes, admission timestamps or a persisted-event guarantee.
type IngestReceiptLookupHandler struct {
	DB *gorm.DB
	SetTenantContext func(*gorm.DB, string) error
	Limiter Limiter
	AllowClient func(string) (bool, error)
}

func (h *IngestReceiptLookupHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	tenant, _ := r.Context().Value(authenticatedIngestTenantKey{}).(string)
	if tenant == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	allowed := true
	if h.AllowClient != nil {
		var err error
		allowed, err = h.AllowClient(tenant)
		if err != nil {
			http.Error(w, "receipt lookup unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	if !allowed || (h.Limiter != nil && !h.Limiter.Allow()) {
		// Advisory minimum delay; token availability is not guaranteed.
		w.Header().Set("Retry-After", "1")
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Events []struct {
			SessionID string `json:"session_id"`
			EventID string `json:"event_id"`
		} `json:"events"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxReceiptLookupBytes)
	dec := json.NewDecoder(r.Body)
	err := dec.Decode(&body)
	if err == nil {
		var extra any
		if trailing := dec.Decode(&extra); trailing != io.EOF {
			err = trailing
			if err == nil { err = errors.New("multiple JSON values") }
		}
	}
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			http.Error(w, "receipt lookup too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid receipt lookup", http.StatusBadRequest)
		}
		return
	}
	if len(body.Events) == 0 || len(body.Events) > maxReceiptLookupEvents {
		http.Error(w, "expected 1 to 100 event IDs", http.StatusBadRequest)
		return
	}
	session := body.Events[0].SessionID
	ids := make([]string, 0, len(body.Events))
	seen := make(map[string]bool, len(body.Events))
	for _, e := range body.Events {
		if session == "" || len(session) > maxReceiptLookupIDBytes || e.SessionID != session || e.EventID == "" || len(e.EventID) > maxReceiptLookupIDBytes || seen[e.EventID] {
			http.Error(w, "expected unique event IDs from one session", http.StatusBadRequest)
			return
		}
		seen[e.EventID] = true
		ids = append(ids, e.EventID)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var found []string
	// Explicit tenant and session predicates remain mandatory even on
	// SQLite or a runtime role that can bypass RLS.
	err = h.DB.Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if h.SetTenantContext != nil {
			if err := h.SetTenantContext(tx, tenant); err != nil { return err }
		}
		return tx.Model(&model.IngestReceipt{}).Where("tenant_id = ? AND session_id = ? AND event_id IN ?", tenant, session, ids).Pluck("event_id", &found).Error
	})
	if err != nil {
		http.Error(w, "receipt lookup unavailable", http.StatusServiceUnavailable)
		return
	}
	confirmed := make(map[string]bool, len(found))
	for _, id := range found { confirmed[id] = true }
	admitted := make([]string, 0, len(found))
	for _, id := range ids {
		if confirmed[id] { admitted = append(admitted, id) }
	}
	// Record only completed database membership checks; an unavailable or
	// rate-limited lookup must never be counted as a missing receipt.
	metrics.IngestReceiptLookupIDs.WithLabelValues("confirmed").Add(float64(len(admitted)))
	metrics.IngestReceiptLookupIDs.WithLabelValues("missing").Add(float64(len(ids)-len(admitted)))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		AdmittedEventIDs []string `json:"admitted_event_ids"`
	}{admitted})
}
