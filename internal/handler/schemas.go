package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type SchemasHandler struct {
	Svc *service.AdminService
	PIIFields []string
	DetectPII bool
}

func (h *SchemasHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, "/schemas")
	path = strings.Trim(path, "/")

	if r.Method == http.MethodPost && strings.HasSuffix(path, "/compatibility") {
		schemaID := strings.TrimSuffix(path, "/compatibility")
		if schemaID == "" || strings.Contains(schemaID, "/") || r.URL.RawQuery != "" {
			http.Error(w, "invalid compatibility parameters", http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, service.MaxSchemaCompatibilityBytes))
		if err != nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) {
				http.Error(w, "compatibility body too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid compatibility body", http.StatusBadRequest)
			}
			return
		}
		schema, err := h.Svc.GetSchema(schemaID)
		if err != nil {
			http.Error(w, "schema not found", http.StatusNotFound)
			return
		}
		result, err := service.CheckVersionedSchemaCompatibility(schema.Definition, string(raw))
		if err != nil {
			http.Error(w, "invalid or unsupported compatibility definition", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
		return
	}

	if r.Method == http.MethodPost && strings.HasSuffix(path, "/validate") {
		schemaID := strings.TrimSuffix(path, "/validate")
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["mode"]) > 1 {
			http.Error(w, "invalid preview parameters", http.StatusBadRequest)
			return
		}
		mode := q.Get("mode")
		if mode != "" && mode != "reject_versioned" {
			http.Error(w, "unsupported preview mode", http.StatusBadRequest)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxIngestRequestBytes)
		var b struct {
			Payload map[string]any `json:"payload"`
		}
		decoder := json.NewDecoder(r.Body)
		if mode == "reject_versioned" { decoder.UseNumber() }
		err = decoder.Decode(&b)
		if err == nil {
			var trailing any
			if nextErr := decoder.Decode(&trailing); nextErr != io.EOF {
				err = nextErr
				if err == nil { err = errors.New("multiple JSON values") }
			}
		}
		if err != nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) { http.Error(w, "preview body too large", http.StatusRequestEntityTooLarge) } else {
				http.Error(w, "invalid preview JSON", http.StatusBadRequest)
			}
			return
		}
		if mode == "reject_versioned" {
			if b.Payload == nil { http.Error(w, "payload object required", http.StatusBadRequest); return }
			value, err := normalizeIngestJSON(b.Payload, true)
			if err != nil { http.Error(w, "invalid preview number", http.StatusBadRequest); return }
			b.Payload = value.(map[string]any)
		}

		schema, err := h.Svc.GetSchema(schemaID)
		if err != nil {
			http.Error(w, "schema not found", http.StatusNotFound)
			return
		}
		var errs []string
		if mode == "reject_versioned" {
			errs, err = service.ValidateVersionedEventAgainstSchema(b.Payload, schema, h.PIIFields, h.DetectPII)
		} else {
			errs, err = service.ValidateEventAgainstSchema(b.Payload, schema)
		}
		if err != nil {
			http.Error(w, "invalid or unsupported schema definition", http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"valid": len(errs) == 0, "errors": errs})
		return
	}

	switch r.Method {
	case http.MethodGet:
		q, parseErr := url.ParseQuery(r.URL.RawQuery)
		if parseErr != nil {
			http.Error(w, "invalid schema list parameters", http.StatusBadRequest)
			return
		}
		for _, key := range []string{"tenant_id", "filter", "dir", "page", "limit", "offset"} {
			if len(q[key]) > 1 {
				http.Error(w, "ambiguous schema list parameter", http.StatusBadRequest)
				return
			}
		}
		tenantID := q.Get("tenant_id")
		list, err := h.Svc.ListSchemas(tenantID)
		if err != nil {
			http.Error(w, "schema list unavailable", http.StatusInternalServerError)
			return
		}
		filter := strings.ToLower(q.Get("filter"))
		if filter != "" {
			filtered := list[:0]
			for _, item := range list {
				if strings.Contains(strings.ToLower(item.Name), filter) {
					filtered = append(filtered, item)
				}
			}
			list = filtered
		}
		sort.SliceStable(list, func(i, j int) bool {
			if q.Get("dir") == "asc" {
				return list[i].Version < list[j].Version
			}
			return list[i].Version > list[j].Version
		})
		if q.Get("page") == "true" {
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
			// Clamp the offset before addition to avoid integer overflow.
			end := total
			if limit < total-offset {
				end = offset + limit
			}
			json.NewEncoder(w).Encode(map[string]any{"items": list[offset:end], "total": total, "limit": limit, "offset": offset})
			return
		}
		json.NewEncoder(w).Encode(list)
	case http.MethodPost:
		var b *struct {
			TenantID   string `json:"tenant_id"`
			Name       string `json:"name"`
			Definition string `json:"definition"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxIngestRequestBytes))
		err := decoder.Decode(&b)
		if err == nil {
			var trailing any
			if nextErr := decoder.Decode(&trailing); nextErr != io.EOF {
				err = nextErr
				if err == nil { err = errors.New("multiple JSON values") }
			}
		}
		if err != nil || b == nil {
			var oversized *http.MaxBytesError
			if errors.As(err, &oversized) {
				http.Error(w, "schema registration body too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "invalid schema registration JSON", http.StatusBadRequest)
			}
			return
		}
		s, err := h.Svc.RegisterSchema(b.TenantID, b.Name, b.Definition)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(s)
	default:
		w.WriteHeader(405)
	}
}
