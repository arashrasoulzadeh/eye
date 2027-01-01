package handler

import (
	"bytes"
	"context"
	"errors"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"slices"

	"github.com/arashrasoulzadeh/eye/internal/sessionauth"
)

// Credential headers are single-valued. Reject repeated fields before
// selecting an authentication path or consulting identity stores.
func rejectRepeatedCredentials(w http.ResponseWriter, r *http.Request, names ...string) bool {
	for _, name := range names {
		if len(r.Header.Values(name)) > 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return true
		}
	}
	return false
}

func secureKeyEqual(expected, actual string) bool {
	if expected == "" || actual == "" {
		return false
	}
	if len(expected) != len(actual) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}

// AdminRoleAuth authorizes OIDC-backed workspace users by durable role while
// preserving shared-key sessions as owner-level access.
func AdminRoleAuth(adminKey string, resolveRole func(email string) (string, bool), allowed []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectRepeatedCredentials(w, r, "x-admin-key", "x-admin-email") { return }
		if !secureKeyEqual(adminKey, r.Header.Get("x-admin-key")) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if email := r.Header.Get("x-admin-email"); email != "" {
			role, ok := resolveRole(email)
			if !ok || !slices.Contains(allowed, role) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// AdminAuth wraps next with a check that the request carries the configured
// admin API key in the x-admin-key header, rejecting anything else with 401.
func AdminAuth(adminKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectRepeatedCredentials(w, r, "x-admin-key") { return }
		key := r.Header.Get("x-admin-key")
		if !secureKeyEqual(adminKey, key) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// TenantOrAdminAuth allows a request through if it carries the admin key
// (x-admin-key), OR — for a POST whose JSON body has a "tenant_id" field —
// a tenant API key (x-api-key) that verify() confirms belongs to that
// tenant. This exists so a public, untrusted client (e.g. the CDN SDK
// running in a browser) can create a session for itself using only its own
// tenant API key, without ever holding the shared admin key: embedding that
// in client-side JS would defeat the whole point of an "admin" key. Routes
// that should stay admin-only (listing/deleting across tenants) are not
// wrapped with this — only session creation needs it.
func TenantOrAdminAuth(adminKey string, verify func(tenantID, apiKey string) bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectRepeatedCredentials(w, r, "x-admin-key", "x-api-key", "x-admin-session") { return }
		admin := secureKeyEqual(adminKey, r.Header.Get("x-admin-key"))
		apiKey := r.Header.Get("x-api-key")
		if r.Method != http.MethodPost {
			if admin { next.ServeHTTP(w,r); return }
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !admin && apiKey == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxSessionRequestBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "session body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid session request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if admin { next.ServeHTTP(w,r); return }
		var b struct { TenantID string `json:"tenant_id"` }
		if json.Unmarshal(body, &b) == nil && b.TenantID != "" && verify(b.TenantID, apiKey) {
			ctx := context.WithValue(r.Context(), authenticatedSessionTenantKey{}, b.TenantID)
			next.ServeHTTP(w,r.WithContext(ctx))
			return
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	})
}

type authenticatedSessionTenantKey struct{}

const maxSessionRequestBytes = 64 << 10

type authenticatedIngestTenantKey struct{}

const maxIngestRequestBytes = 4 << 20

// TenantIngestAuth authenticates a batch by resolving its session IDs to one
// tenant and verifying the caller's tenant API key. Admin callers remain
// allowed for replay/internal workflows. The body is restored before the
// wrapped handler runs.
func TenantIngestAuth(adminKey string, verify func(tenantID, apiKey string) bool, lookup func(sessionID string) (string, bool), next http.Handler) http.Handler {
	return TenantIngestAuthWithBatch(adminKey, func(_ context.Context, sessions []string, apiKey string) (string, bool) {
		tenantID := ""
		for _, sessionID := range sessions {
			resolved, ok := lookup(sessionID)
			if !ok || resolved == "" || (tenantID != "" && tenantID != resolved) { return "", false }
			tenantID = resolved
		}
		return tenantID, tenantID != "" && verify(tenantID, apiKey)
	}, next)
}

// TenantIngestAuthWithBatch keeps the HTTP contract while allowing a
// credential-gated database bootstrap to resolve all sessions at once.
func TenantIngestAuthWithBatch(adminKey string, authenticate func(context.Context, []string, string) (string, bool), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectRepeatedCredentials(w, r, "x-admin-key", "x-api-key") { return }
		r.Body = http.MaxBytesReader(w, r.Body, maxIngestRequestBytes)
		if secureKeyEqual(adminKey, r.Header.Get("x-admin-key")) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("x-api-key") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "ingest body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var envelope struct {
			Events []struct {
				SessionID string `json:"session_id"`
			} `json:"events"`
		}
		if json.Unmarshal(body, &envelope) != nil || len(envelope.Events) == 0 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sessions := make([]string, 0)
		seen := make(map[string]bool)
		for _, event := range envelope.Events {
			if event.SessionID == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if !seen[event.SessionID] {
				seen[event.SessionID] = true
				sessions = append(sessions, event.SessionID)
			}
		}
		tenantID, ok := authenticate(r.Context(), sessions, r.Header.Get("x-api-key"))
		if !ok || tenantID == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		ctx := context.WithValue(r.Context(), authenticatedIngestTenantKey{}, tenantID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ClientSessionIngestAuth verifies proof of session possession before tenant
// authentication or receipt lookup. JSON RawMessage preserves payload number
// precision and event content. Internal/admin callers keep canonical IDs.
func ClientSessionIngestAuth(adminKey string, next http.Handler) http.Handler {
	return ClientSessionIngestAuthWithLegacy(adminKey, false, next)
}

// ClientSessionIngestAuthWithLegacy supports the explicitly staged rollout.
func ClientSessionIngestAuthWithLegacy(adminKey string, allowLegacy bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rejectRepeatedCredentials(w, r, "x-admin-key", "x-api-key") {
			return
		}
		if secureKeyEqual(adminKey, r.Header.Get("x-admin-key")) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("x-api-key") == "" {
			http.Error(w, "unauthorized", 401)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxIngestRequestBytes)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				http.Error(w, "ingest body too large", 413)
			} else {
				http.Error(w, "unauthorized", 401)
			}
			return
		}
		var envelope map[string]json.RawMessage
		var events []map[string]json.RawMessage
		if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope["events"], &events) != nil || len(events) == 0 {
			http.Error(w, "unauthorized", 401)
			return
		}
		for _, event := range events {
			var cap string
			if json.Unmarshal(event["session_id"], &cap) != nil {
				http.Error(w, "unauthorized", 401)
				return
			}
			id, ok := sessionauth.ClientID(cap, allowLegacy)
			if !ok {
				http.Error(w, "unauthorized", 401)
				return
			}
			event["session_id"], _ = json.Marshal(id)
		}
		envelope["events"], err = json.Marshal(events)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		raw, err = json.Marshal(envelope)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r.ContentLength = int64(len(raw))
		next.ServeHTTP(w, r)
	})
}
