package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type CohortPreviewHandler struct{ Svc *service.QueryService }

func (h *CohortPreviewHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if len(r.URL.RawQuery) > 16384 {
		http.Error(w, "invalid cohort preview", 400)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid cohort preview", 400)
		return
	}
	for key := range q {
		switch key {
		case "tenant_id", "from_ts", "to_ts", "mode", "event", "min_count", "max_count":
		default:
			http.Error(w, "unsupported cohort preview filter", 400)
			return
		}
	}
	for _, k := range []string{"tenant_id", "from_ts", "to_ts", "mode"} {
		if len(q[k]) != 1 {
			http.Error(w, "invalid cohort preview scope", 400)
			return
		}
	}
	from, e1 := strconv.ParseInt(q.Get("from_ts"), 10, 64)
	to, e2 := strconv.ParseInt(q.Get("to_ts"), 10, 64)
	if e1 != nil || e2 != nil || len(q["event"]) != len(q["min_count"]) || len(q["event"]) < 1 || len(q["event"]) > 5 {
		http.Error(w, "invalid cohort preview conditions", 400)
		return
	}
	if len(q["max_count"]) != 0 && len(q["max_count"]) != len(q["event"]) {
		http.Error(w, "invalid cohort bounds", 400)
		return
	}
	conditions := make([]service.CohortCondition, len(q["event"]))
	for i, event := range q["event"] {
		n, err := strconv.Atoi(q["min_count"][i])
		if err != nil {
			http.Error(w, "invalid cohort threshold", 400)
			return
		}
		conditions[i] = service.CohortCondition{Event: event, MinCount: n}
		if len(q["max_count"]) > 0 && q["max_count"][i] != "" {
			max, err := strconv.Atoi(q["max_count"][i])
			if err != nil {
				http.Error(w, "invalid cohort bounds", 400)
				return
			}
			conditions[i].MaxCount = &max
		}
	}
	count, err := h.Svc.PreviewCohort(r.Context(), q.Get("tenant_id"), from, to, q.Get("mode"), conditions)
	if errors.Is(err, service.ErrCohortPreviewInput) {
		http.Error(w, "invalid cohort preview", 400)
		return
	}
	if err != nil {
		http.Error(w, "cohort preview unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int64{"sessions": count})
}
