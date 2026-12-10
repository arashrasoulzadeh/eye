package handler

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/model"
)

// ExportHandler serves GET /export/events?tenant_id=...&format=csv|json&from_ts=&to_ts=&event_name=.
// It reuses QueryService's existing filter logic so export results are
// always scoped/consistent with the regular /query endpoint, and streams
// up to a generous page size rather than the default /query limit.
type ExportHandler struct{ Svc *service.QueryService }

func (h *ExportHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	if parseErr != nil {
		http.Error(w, "invalid export query", http.StatusBadRequest)
		return
	}
	if q.Has("complete") {
		if len(q["complete"]) != 1 || q.Get("complete") != "true" {
			http.Error(w, "invalid complete export request", http.StatusBadRequest)
			return
		}
		h.complete(w, r, q)
		return
	}
	// Never silently select the first of multiple conflicting filters.
	for _, key := range []string{"tenant_id", "format", "session_id", "event_name", "from_ts", "to_ts"} {
		if len(q[key]) > 1 {
			http.Error(w, "ambiguous export filter", http.StatusBadRequest)
			return
		}
	}
	tenantID := q.Get("tenant_id")
	if tenantID == "" {
		http.Error(w, "tenant_id is required", http.StatusBadRequest)
		return
	}
	format := q.Get("format")
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		http.Error(w, "format must be json or csv", http.StatusBadRequest)
		return
	}

	f := service.EventFilter{
		TenantID:  tenantID,
		SessionID: q.Get("session_id"),
		EventName: q.Get("event_name"),
	}
	if v := q.Get("from_ts"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.Error(w, "invalid export timestamp", http.StatusBadRequest)
			return
		}
		f.FromTS = &n
	}
	if v := q.Get("to_ts"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			http.Error(w, "invalid export timestamp", http.StatusBadRequest)
			return
		}
		f.ToTS = &n
	}

	if f.FromTS != nil && f.ToTS != nil && *f.FromTS > *f.ToTS {
		http.Error(w, "invalid export time range", http.StatusBadRequest)
		return
	}

	limit := 100000
	// Export raw events from a fresh read rather than a cached query result.
	events, err := h.Svc.FilterFreshContext(r.Context(), f, limit, 0)
	if err != nil {
		http.Error(w, "event export unavailable", http.StatusInternalServerError)
		return
	}

	if format == "json" {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="events.json"`)
		json.NewEncoder(w).Encode(events)
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="events.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"event_id", "session_id", "tenant_id", "event_name", "client_ts", "ingest_ts", "payload", "dims", "source"})
	for _, e := range events {
		_ = cw.Write([]string{
			csvSafeCell(e.EventID),
			csvSafeCell(e.SessionID),
			csvSafeCell(e.TenantID),
			csvSafeCell(e.EventName),
			strconv.FormatInt(e.ClientTS, 10),
			e.IngestTS.UTC().Format("2006-01-02T15:04:05Z07:00"),
			csvSafeCell(e.Payload),
			csvSafeCell(e.Dims),
			csvSafeCell(e.Source),
		})
	}
	cw.Flush()
}

// csvSafeCell protects spreadsheet consumers without changing the raw JSON
// export. Numeric timestamps are generated separately from trusted integers.
func csvSafeCell(value string) string {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(value, "\t") || strings.HasPrefix(value, "\r") || strings.HasPrefix(value, "\n") ||
		(trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0]))) {
		return "'" + value
	}
	return value
}

// complete provides a bounded all-or-error contract for scheduled export jobs.
// Existing manual export clients retain the legacy behavior.
func (h *ExportHandler) complete(w http.ResponseWriter, r *http.Request, q url.Values) {
	for _, key := range []string{"tenant_id", "from_ts", "to_ts", "limit"} {
		if len(q[key]) != 1 {
			http.Error(w, "complete export requires tenant, bounds and limit", http.StatusBadRequest)
			return
		}
	}
	for _, key := range []string{"format", "session_id", "event_name"} {
		if len(q[key]) > 1 {
			http.Error(w, "ambiguous export filter", http.StatusBadRequest)
			return
		}
	}
	for key := range q {
		switch key {
		case "complete", "tenant_id", "from_ts", "to_ts", "limit", "format", "session_id", "event_name":
		default:
			http.Error(w, "unsupported complete export filter", http.StatusBadRequest)
			return
		}
	}
	tenant := q.Get("tenant_id")
	from, fromErr := strconv.ParseInt(q.Get("from_ts"), 10, 64)
	to, toErr := strconv.ParseInt(q.Get("to_ts"), 10, 64)
	limit, limitErr := strconv.Atoi(q.Get("limit"))
	if strings.TrimSpace(tenant) == "" || len(tenant) > 256 || len(q.Get("session_id")) > 256 ||
		len(q.Get("event_name")) > 1024 || fromErr != nil || toErr != nil ||
		from < 0 || to < from || to-from > 31*86400000 ||
		limitErr != nil || limit < 1 || limit > 1000 ||
		(q.Get("format") != "" && q.Get("format") != "json") {
		http.Error(w, "invalid complete export scope or limit", http.StatusBadRequest)
		return
	}
	rows, err := h.Svc.FilterFreshContext(r.Context(), service.EventFilter{
		TenantID: tenant, SessionID: q.Get("session_id"), EventName: q.Get("event_name"),
		FromTS: &from, ToTS: &to,
	}, limit+1, 0)
	if err != nil {
		http.Error(w, "complete export unavailable", http.StatusServiceUnavailable)
		return
	}
	if len(rows) > limit {
		http.Error(w, "export exceeds requested row limit; narrow the range", http.StatusUnprocessableEntity)
		return
	}
	if rows == nil { rows = []model.Event{} }
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="events.json"`)
	w.Header().Set("X-Eye-Export-Complete", "true")
	_ = json.NewEncoder(w).Encode(rows)
}
