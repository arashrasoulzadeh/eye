package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"net/http/httptest"
	"testing"
)

func TestHealthHandler(t *testing.T) {
	h := HealthHandler{}
	t.Run("reports healthy without credentials", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != http.StatusOK || res.Body.String() != "{\"status\":\"ok\"}\n" {
			t.Fatalf("unexpected health response: %d %q", res.Code, res.Body.String())
		}
	})
	t.Run("rejects non GET", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want %d", res.Code, http.StatusMethodNotAllowed)
		}
	})
}

func TestReadinessHandler(t *testing.T) {
 for _, tc := range []struct {
  name string
  ping func(context.Context) error
  want int
 }{
  {"healthy", func(ctx context.Context) error {
   deadline, ok := ctx.Deadline()
   if !ok || time.Until(deadline) > 2*time.Second { t.Error("missing bounded deadline") }
   return nil
  }, http.StatusOK},
  {"database unavailable", func(context.Context) error { return errors.New("private database address") }, http.StatusServiceUnavailable},
  {"not configured", nil, http.StatusServiceUnavailable},
 } {
  t.Run(tc.name, func(t *testing.T) {
   res := httptest.NewRecorder()
   ReadinessHandler{Ping: tc.ping}.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/readyz", nil))
   if res.Code != tc.want { t.Fatalf("status = %d, want %d", res.Code, tc.want) }
   if strings.Contains(res.Body.String(), "private database address") { t.Fatal("dependency error leaked") }
   if res.Header().Get("Cache-Control") != "no-store" { t.Fatal("readiness must not be cached") }
   if tc.want == http.StatusOK && res.Body.String() != "{\"status\":\"ready\"}\n" { t.Fatal(res.Body.String()) }
   if tc.want != http.StatusOK && res.Body.String() != "{\"status\":\"not_ready\"}\n" { t.Fatal(res.Body.String()) }
  })
 }
 t.Run("cancelled request", func(t *testing.T) {
  ctx, cancel := context.WithCancel(context.Background())
  cancel()
  req := httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx)
  res := httptest.NewRecorder()
  ReadinessHandler{Ping: func(ctx context.Context) error { return ctx.Err() }}.ServeHTTP(res, req)
  if res.Code != http.StatusServiceUnavailable { t.Fatalf("status = %d", res.Code) }
 })
 t.Run("rejects mutation", func(t *testing.T) {
  res := httptest.NewRecorder()
  ReadinessHandler{Ping: func(context.Context) error { t.Fatal("unexpected ping"); return nil }}.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/readyz", nil))
  if res.Code != http.StatusMethodNotAllowed || res.Header().Get("Allow") != http.MethodGet { t.Fatalf("status = %d", res.Code) }
 })
}
