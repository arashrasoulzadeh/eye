package handler

import (
	"encoding/json"
	"context"
	"time"
	"net/http"
)

// HealthHandler is intentionally unauthenticated so reverse proxies and
// container orchestrators can check liveness without possessing admin or
// tenant credentials.
type HealthHandler struct{}

func (HealthHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

 // ReadinessHandler checks the database using a bounded request context.
 // Dependency details are intentionally not exposed to unauthenticated callers.
 type ReadinessHandler struct {
  Ping func(context.Context) error
 }

 func (h ReadinessHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
  if r.Method != http.MethodGet {
   w.Header().Set("Allow", http.MethodGet)
   http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
   return
  }
  ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
  defer cancel()
  w.Header().Set("Content-Type", "application/json")
  w.Header().Set("Cache-Control", "no-store")
  status := "ready"
  if h.Ping == nil || h.Ping(ctx) != nil || ctx.Err() != nil {
   status = "not_ready"
   w.WriteHeader(http.StatusServiceUnavailable)
  }
  _ = json.NewEncoder(w).Encode(map[string]string{"status": status})
 }
