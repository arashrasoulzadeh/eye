package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORSExposesRetryAfterToAllowedOrigins(t *testing.T) {
	for _, tc := range []struct{ name, configured, origin string; allowed bool }{
		{"allowed", "https://app.example", "https://app.example", true},
		{"denied", "https://app.example", "https://other.example", false},
		{"wildcard", "*", "https://app.example", true},
		{"same origin", "*", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := cors(tc.configured, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			req := httptest.NewRequest(http.MethodPost, "/ingest", strings.NewReader("{}"))
			if tc.origin != "" { req.Header.Set("Origin", tc.origin) }
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
				t.Fatalf("throttle response changed: %d %v", w.Code, w.Header())
			}
			if got := strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "Retry-After"); got != tc.allowed {
				t.Fatalf("exposed=%v want %v", got, tc.allowed)
			}
			if tc.allowed && w.Header().Get("Access-Control-Allow-Origin") != tc.origin {
				t.Fatal("allowed origin not reflected")
			}
		})
	}
}
