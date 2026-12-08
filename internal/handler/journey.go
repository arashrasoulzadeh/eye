package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

// JourneyHandler serves GET /analytics/journeys through the admin boundary.
type JourneyHandler struct{ Svc *service.AnalyticsService }

func (h *JourneyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if len(r.URL.RawQuery) > 16384 {
		http.Error(w, "journey query too large", http.StatusBadRequest)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["tenant_id"]) != 1 || len(q["from_ts"]) != 1 || len(q["to_ts"]) != 1 {
		http.Error(w, "tenant and time range required", http.StatusBadRequest)
		return
	}
	from, fromErr := strconv.ParseInt(q.Get("from_ts"), 10, 64)
	to, toErr := strconv.ParseInt(q.Get("to_ts"), 10, 64)
	if fromErr != nil || toErr != nil {
		http.Error(w, "invalid journey time range", http.StatusBadRequest)
		return
	}
	result, err := h.Svc.Journey(r.Context(), q.Get("tenant_id"), from, to, q["step"])
	switch {
	case errors.Is(err, service.ErrJourneyInput):
		http.Error(w, "invalid journey scope or path", http.StatusBadRequest)
	case errors.Is(err, service.ErrJourneyLimit):
		http.Error(w, "journey event limit exceeded", http.StatusUnprocessableEntity)
	case err != nil:
		http.Error(w, "journey unavailable", http.StatusServiceUnavailable)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	}
}
