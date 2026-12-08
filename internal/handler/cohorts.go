package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"gorm.io/gorm"
	"net/http"
	"sort"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type CohortsHandler struct{ Svc *service.CohortService }

func (h *CohortsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["tenant_id"]) > 1 || (q.Has("tenant_id") && strings.TrimSpace(q.Get("tenant_id")) == "") {
		http.Error(w, "invalid cohort tenant", http.StatusBadRequest)
		return
	}
	tenant := q.Get("tenant_id")
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/cohorts"), "/")
	writeError := func(err error) {
		status := http.StatusServiceUnavailable
		if errors.Is(err, gorm.ErrRecordNotFound) { status = http.StatusNotFound }
		if errors.Is(err, service.ErrCohortMemberLimit) { status = http.StatusUnprocessableEntity }
		http.Error(w, "cohort operation unavailable", status)
	}

	if r.Method == http.MethodPost && strings.HasSuffix(path, "/materialize") {
		id := strings.TrimSuffix(path, "/materialize")
		n, err := h.Svc.MaterializeForTenant(r.Context(), id, tenant)
		if err != nil {
			writeError(err)
			return
		}
		json.NewEncoder(w).Encode(map[string]int{"members": n})
		return
	}
	if r.Method == http.MethodGet && strings.HasSuffix(path, "/members") {
		id := strings.TrimSuffix(path, "/members")
		members, err := h.Svc.ListMembersForTenant(r.Context(), id, tenant)
		if err != nil {
			writeError(err)
			return
		}
		json.NewEncoder(w).Encode(members)
		return
	}
	if path != "" && r.Method == http.MethodDelete {
		if err := h.Svc.DeleteForTenant(r.Context(), path, tenant); err != nil {
			writeError(err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.Method {
	case http.MethodGet:
		list, err := h.Svc.List(tenant)
		if err != nil {
			writeError(err)
			return
		}
		filter := strings.ToLower(r.URL.Query().Get("filter"))
		if filter != "" {
			filtered := list[:0]
			for _, item := range list {
				if strings.Contains(strings.ToLower(item.Name), filter) || strings.Contains(strings.ToLower(item.EventName), filter) || strings.Contains(strings.ToLower(item.RuleJSON), filter) {
					filtered = append(filtered, item)
				}
			}
			list = filtered
		}
		sort.SliceStable(list, func(i, j int) bool {
			if r.URL.Query().Get("dir") == "asc" {
				return list[i].CreatedAt < list[j].CreatedAt
			}
			return list[i].CreatedAt > list[j].CreatedAt
		})
		if r.URL.Query().Get("page") == "true" {
			total := len(list)
			limit := queryInt(r, "limit", 10)
			offset := queryInt(r, "offset", 0)
			if limit < 1 {
				limit = 10
			}
			if offset < 0 {
				offset = 0
			}
			if offset > total {
				offset = total
			}
			end := offset + min(limit, total-offset)
			json.NewEncoder(w).Encode(map[string]any{"items": list[offset:end], "total": total, "limit": limit, "offset": offset})
			return
		}
		json.NewEncoder(w).Encode(list)
	case http.MethodPost:
		var b struct {
			TenantID  string `json:"tenant_id"`
			Name      string `json:"name"`
			EventName string `json:"event_name"`
			MinCount  int    `json:"min_count"`
			Rule *service.AdvancedCohortRule `json:"rule"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&b); err != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid cohort definition", http.StatusBadRequest)
			return
		}
		if tenant != "" && tenant != b.TenantID { http.Error(w, "tenant mismatch",400); return }
		if b.Rule != nil {
			if b.EventName != "" || b.MinCount != 0 {http.Error(w,"ambiguous cohort definition",400);return}
			c, err := h.Svc.CreateAdvanced(b.TenantID,b.Name,*b.Rule)
			if errors.Is(err,service.ErrCohortPreviewInput) {http.Error(w,"invalid advanced cohort",400);return}
			if err != nil {writeError(err);return}
			json.NewEncoder(w).Encode(c)
			return
		}
		c, err := h.Svc.Create(b.TenantID, b.Name, b.EventName, b.MinCount)
		if err != nil {
			writeError(err)
			return
		}
		json.NewEncoder(w).Encode(c)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
