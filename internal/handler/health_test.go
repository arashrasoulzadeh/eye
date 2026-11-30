package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
		check func(context.Context) error
		want int
		body string
	}{
		{"ready", func(ctx context.Context) error {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > 2*time.Second { t.Error("missing readiness deadline") }
			return nil
		}, http.StatusOK, "{\"status\":\"ok\"}\n"},
		{"database failure", func(context.Context) error { return errors.New("private connection details") }, http.StatusServiceUnavailable, "{\"status\":\"unavailable\"}\n"},
		{"missing check", nil, http.StatusServiceUnavailable, "{\"status\":\"unavailable\"}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			ReadinessHandler{Check: tc.check}.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if res.Code != tc.want || res.Body.String() != tc.body || res.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected readiness response: %d %q", res.Code, res.Body.String())
			}
		})
	}
	t.Run("cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		res := httptest.NewRecorder()
		ReadinessHandler{Check: func(ctx context.Context) error { return ctx.Err() }}.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx))
		if res.Code != http.StatusServiceUnavailable { t.Fatalf("status = %d", res.Code) }
	})
	t.Run("method", func(t *testing.T) {
		res := httptest.NewRecorder()
		ReadinessHandler{Check: func(context.Context) error { t.Fatal("unexpected database check"); return nil }}.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/readyz", nil))
		if res.Code != http.StatusMethodNotAllowed || res.Header().Get("Allow") != http.MethodGet { t.Fatalf("status = %d", res.Code) }
	})
}
