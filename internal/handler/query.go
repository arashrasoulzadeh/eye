package handler

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type QueryHandler struct {
	Svc          *service.QueryService
	Intelligence *service.UserIntelligenceService
}
type queryCursor struct {
	ClientTS int64  `json:"client_ts"`
	EventID  string `json:"event_id"`
}

func (h *QueryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	if parseErr != nil {
		http.Error(w, "invalid query parameters", http.StatusBadRequest)
		return
	}

	// Reject ambiguous or malformed filters instead of widening the read.
	for _, key := range []string{"limit", "offset", "from_ts", "to_ts", "cursor", "tenant_id", "session_id", "event_name", "dims_contains", "sort", "search", "fresh", "page"} {
		if len(q[key]) > 1 {
			http.Error(w, "duplicate query parameter", http.StatusBadRequest)
			return
		}
	}
	for _, key := range []string{"fresh", "page"} {
		if q.Has(key) && q.Get(key) != "true" && q.Get(key) != "false" {
			http.Error(w, "invalid query mode", http.StatusBadRequest)
			return
		}
	}
	limit := 100
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > service.MaxQueryPageSize {
			http.Error(w, "limit must be between 1 and 1000", http.StatusBadRequest)
			return
		}
		limit = n
	}
	offset := 0
	if q.Has("offset") {
		n, err := strconv.Atoi(q.Get("offset"))
		if err != nil || n < 0 {
			http.Error(w, "invalid offset", http.StatusBadRequest)
			return
		}
		offset = n
	}

	f := service.EventFilter{
		TenantID:     q.Get("tenant_id"),
		SessionID:    q.Get("session_id"),
		EventName:    q.Get("event_name"),
		DimsContains: q.Get("dims_contains"),
		SearchText: q.Get("search"),
		SortDesc:     q.Get("sort") == "desc",
	}
	if raw := q.Get("cursor"); raw != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		var cursor queryCursor
		if err != nil || json.Unmarshal(decoded, &cursor) != nil || cursor.EventID == "" {
			http.Error(w, "invalid cursor", http.StatusBadRequest)
			return
		}
		f.AfterClientTS = &cursor.ClientTS
		f.AfterEventID = cursor.EventID
	}
	for _, bound := range []struct{ key string; target **int64 }{
		{"from_ts", &f.FromTS}, {"to_ts", &f.ToTS},
	} {
		if q.Has(bound.key) {
			n, err := strconv.ParseInt(q.Get(bound.key), 10, 64)
			if err != nil {
				http.Error(w, "invalid time bound", http.StatusBadRequest)
				return
			}
			*bound.target = &n
		}
	}
	if f.FromTS != nil && f.ToTS != nil && *f.FromTS > *f.ToTS {
		http.Error(w, "inverted time range", http.StatusBadRequest)
		return
	}

	if q.Has("search") {
		if f.SearchText == "" || service.ValidateEventTextSearch(f) != nil {
			http.Error(w, "invalid event text search scope or term", http.StatusBadRequest)
			return
		}
	}
	filter := h.Svc.FilterContext
	if q.Get("fresh") == "true" {
		if f.TenantID == "" || f.SessionID == "" || limit > 500 {
			http.Error(w, "fresh history requires tenant and session scope and limit <= 500", http.StatusBadRequest)
			return
		}
		filter = h.Svc.FilterFreshContext
	}
	list, err := filter(r.Context(), f, limit, offset)
	if err != nil {
		if f.SearchText != "" { http.Error(w, "event search unavailable", http.StatusServiceUnavailable) } else { http.Error(w, "event query unavailable", http.StatusInternalServerError) }
		return
	}
	list = attachEventTags(r.Context(), h.Intelligence, list)
	if q.Get("page") == "true" {
		total, countErr := h.Svc.CountContext(r.Context(), f)
		if countErr != nil {
			if f.SearchText != "" { http.Error(w, "event search unavailable", http.StatusServiceUnavailable) } else { http.Error(w, "event query unavailable", http.StatusInternalServerError) }
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"items": list, "total": total, "limit": limit, "offset": offset})
		return
	}
	if len(list) == limit {
		last := list[len(list)-1]
		encoded, _ := json.Marshal(queryCursor{ClientTS: last.ClientTS, EventID: last.EventID})
		w.Header().Set("X-Next-Cursor", base64.RawURLEncoding.EncodeToString(encoded))
	}
	json.NewEncoder(w).Encode(list)
}
