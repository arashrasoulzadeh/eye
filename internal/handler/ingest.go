package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/metrics"
)

// Ingester is satisfied by both the synchronous IngestService and the async
// StreamIngestPipeline, so IngestHandler can front either.
type Ingester interface {
	Ingest(events []map[string]any) (int, int)
}

// TenantIngester rechecks the verified tenant at the service boundary.
type TenantIngester interface {
	IngestForTenant(tenantID string, events []map[string]any) (int, int)
}

// Sampler decides, per event, whether to admit it into the ingest path at
// all. Satisfied by *service.SamplingController; left nil (the zero value
// for a plain IngestHandler) disables sampling entirely so every existing
// caller/test that doesn't care about Phase 8 is unaffected.
type Sampler interface {
	Accept() bool
}

// Limiter is satisfied by *service.LiveRateLimiter. Nil (the zero value)
// means unlimited, so every existing caller/test that doesn't set it is
// unaffected.
type Limiter interface {
	Allow() bool
}

type IngestHandler struct {
	Svc Ingester
	// Sampler, if set, is consulted once per event before it reaches Svc.
	// A dropped event counts toward "rejected" in the response and toward
	// IngestTotal{status="sampled"} rather than IngestErrorsTotal, since it's
	// an intentional load-shedding decision, not a failure.
	Sampler Sampler
	// Limiter, if set, gates the whole request before decoding. Rejected
	// requests get a 429, matching the separate collector binary's existing
	// per-tenant rate-limit behavior, but driven by live admin settings.
	Limiter Limiter
}

func (h *IngestHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if h.Limiter != nil && !h.Limiter.Allow() {
		metrics.IngestErrorsTotal.WithLabelValues("rate_limited").Inc()
		metrics.IngestLatency.Observe(time.Since(start).Seconds())
		// Advisory minimum delay; token availability is not guaranteed.
		w.Header().Set("Retry-After", "1")
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	var body struct {
		Events []map[string]any `json:"events"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxIngestRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	err := decoder.Decode(&body)
	if err == nil {
		var extra any
		if trailing := decoder.Decode(&extra); trailing != io.EOF {
			err = trailing
			if err == nil { err = errors.New("multiple JSON values") }
		}
	}
	if err == nil {
		for _, event := range body.Events {
			for key, value := range event {
				event[key], err = normalizeIngestJSON(value, key == "payload" || key == "dims")
				if err != nil { break }
			}
			if err != nil { break }
		}
	}
	if err != nil {
		metrics.IngestErrorsTotal.WithLabelValues("decode").Inc()
		metrics.IngestLatency.Observe(time.Since(start).Seconds())
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "ingest body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid ingest JSON", http.StatusBadRequest)
		}
		return
	}
	events := body.Events
	// Opt-in diagnostics preserve the existing two-field response by default.
	// Indices refer to the original request, not the filtered service batch.
	details := r.URL.Query().Get("sampling_details") == "1"
	var sampledIndices []int
	if details {
		sampledIndices = make([]int, 0)
	}
	sampled := 0
	if h.Sampler != nil {
		kept := make([]map[string]any, 0, len(events))
		for i, e := range events {
			if h.Sampler.Accept() {
				kept = append(kept, e)
			} else {
				sampled++
				if details {
					sampledIndices = append(sampledIndices, i)
				}
			}
		}
		events = kept
	}
	var a, rej int
	if tenant, _ := r.Context().Value(authenticatedIngestTenantKey{}).(string); tenant != "" {
		scoped, ok := h.Svc.(TenantIngester)
		if !ok {
			http.Error(w, "tenant-scoped ingestion unavailable", http.StatusServiceUnavailable)
			return
		}
		a, rej = scoped.IngestForTenant(tenant, events)
	} else {
		a, rej = h.Svc.Ingest(events)
	}
	metrics.IngestTotal.WithLabelValues("accepted").Add(float64(a))
	metrics.IngestTotal.WithLabelValues("rejected").Add(float64(rej))
	if sampled > 0 {
		metrics.IngestTotal.WithLabelValues("sampled").Add(float64(sampled))
	}
	metrics.IngestLatency.Observe(time.Since(start).Seconds())
	if details {
		json.NewEncoder(w).Encode(struct {
			Accepted int `json:"accepted"`
			Rejected int `json:"rejected"`
			Sampled int `json:"sampled"`
			SampledIndices []int `json:"sampled_indices"`
		}{a, rej + sampled, sampled, sampledIndices})
		return
	}
	json.NewEncoder(w).Encode(map[string]int{"accepted": a, "rejected": rej + sampled})
}

// Preserve large integer literals in event content rather than rounding them
// through binary64. Ordinary numbers retain the previous float64 normalization
// (including content hashes for equivalent spellings such as 1 and 1.0).
// Envelope fields retain their existing numeric representation and validation.
func normalizeIngestJSON(value any, preserveLargeInts bool) (any, error) {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil { return nil, err }
		if preserveLargeInts && (f >= 1<<53 || f <= -(1<<53)) && !strings.ContainsAny(v.String(), ".eE") {
			return v, nil
		}
		return f, nil
	case map[string]any:
		for key, item := range v {
			normalized, err := normalizeIngestJSON(item, preserveLargeInts)
			if err != nil { return nil, err }
			v[key] = normalized
		}
	case []any:
		for i, item := range v {
			normalized, err := normalizeIngestJSON(item, preserveLargeInts)
			if err != nil { return nil, err }
			v[i] = normalized
		}
	}
	return value, nil
}
