package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type NaturalAnalyticsHandler struct{ Svc *service.AnalyticsService }

const maxNaturalAnalyticsRequestBytes = 4096

var errNaturalAnalyticsRequest = errors.New("invalid question request")

// Decode exactly the documented fields. The standard struct decoder accepts
// duplicate members and case-insensitive aliases, which can obscure scope.
func decodeNaturalAnalyticsRequest(raw []byte) (service.NaturalAnalyticsRequest, error) {
	var input service.NaturalAnalyticsRequest
	if !utf8.Valid(raw) {
		return input, errNaturalAnalyticsRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return input, errNaturalAnalyticsRequest
	}
	seen := make(map[string]bool, 4)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return input, errNaturalAnalyticsRequest
		}
		seen[key] = true
		switch key {
		case "tenant_id", "question":
			var value *string
			if decoder.Decode(&value) != nil || value == nil {
				return input, errNaturalAnalyticsRequest
			}
			if key == "tenant_id" {
				input.TenantID = *value
			} else {
				input.Question = *value
			}
		case "from_ts", "to_ts":
			var value *int64
			if decoder.Decode(&value) != nil || value == nil {
				return input, errNaturalAnalyticsRequest
			}
			if key == "from_ts" {
				input.FromTS = *value
			} else {
				input.ToTS = *value
			}
		default:
			return input, errNaturalAnalyticsRequest
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') || len(seen) != 4 {
		return input, errNaturalAnalyticsRequest
	}
	if _, err := decoder.Token(); err != io.EOF {
		return input, errNaturalAnalyticsRequest
	}
	return input, nil
}

func (h *NaturalAnalyticsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" || r.Body == nil {
		http.Error(w, "invalid question request", 400)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxNaturalAnalyticsRequestBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "question request too large", 413)
		} else {
			http.Error(w, "invalid question request", 400)
		}
		return
	}
	input, err := decodeNaturalAnalyticsRequest(raw)
	if err != nil {
		http.Error(w, "invalid question request", 400)
		return
	}
	result, err := h.Svc.AskNaturalAnalytics(r.Context(), input)
	if errors.Is(err, service.ErrNaturalAnalyticsInput) {
		http.Error(w, "unsupported analytics question or scope", 400)
		return
	}
	if err != nil {
		http.Error(w, "analytics answer unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
