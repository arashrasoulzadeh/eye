package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type QueryExplorerHandler struct { Svc *service.QueryService }

const maxExplorerRequestBytes = 32768

// Decode one bounded, non-null JSON object, preserving unknown-field rejection.
func readExplorerBody[T any](w http.ResponseWriter, r *http.Request) (*T, bool) {
	if r.Body == nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxExplorerRequestBytes))
	if err != nil {
		var oversized *http.MaxBytesError
		if errors.As(err, &oversized) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid request", http.StatusBadRequest)
		}
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var input *T
	if decoder.Decode(&input) != nil || input == nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return nil, false
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return nil, false
	}
	return input, true
}

func (h *QueryExplorerHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["tenant_id"]) > 1 || len(q["mode"]) > 1 {
		http.Error(w, "invalid query parameters", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodGet {
		properties, err := h.Svc.ExplorerProperties(r.Context(), q.Get("tenant_id"))
		if err != nil {
			http.Error(w, "schema discovery failed", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(properties)
		return
	}
	if q.Get("mode") == "dimensions" {
		input, ok := readExplorerBody[service.DimensionInput](w, r)
		if !ok { return }
		result, err := h.Svc.AnalyzeDimensions(r.Context(), *input)
		if err != nil {
			http.Error(w, "dimension analysis failed", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
		return
	}
	type sqlRequest struct {
		Tenant string `json:"tenant_id"`
		SQL string `json:"sql"`
		From int64 `json:"from_ts"`
		To int64 `json:"to_ts"`
	}
	input, ok := readExplorerBody[sqlRequest](w, r)
	if !ok { return }
	result, err := h.Svc.Explore(r.Context(), input.Tenant, input.SQL, input.From, input.To)
	if err != nil {
		http.Error(w, "query failed", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
