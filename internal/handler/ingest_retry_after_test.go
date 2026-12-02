package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type retryAfterDenyLimiter struct{}
func (retryAfterDenyLimiter) Allow() bool { return false }

func TestIngestRequestThrottleRetryAfter(t *testing.T) {
	for _, path := range []string{"/ingest", "/ingest/stream", "/ingest/receipts"} {
		t.Run(path, func(t *testing.T) {
			var h http.Handler = &IngestHandler{Limiter: retryAfterDenyLimiter{}}
			if path == "/ingest/receipts" {
				h = &IngestReceiptLookupHandler{Limiter: retryAfterDenyLimiter{}}
			}
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
			req = req.WithContext(context.WithValue(req.Context(), authenticatedIngestTenantKey{}, "tenant"))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
				t.Fatalf("status=%d Retry-After=%q", w.Code, w.Header().Get("Retry-After"))
			}
		})
	}
}
