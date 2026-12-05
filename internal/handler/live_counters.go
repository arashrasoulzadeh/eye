package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

// LiveCountersHandler serves a Server-Sent Events stream of a tenant's
// running event count, bridging the browser (which can't speak gRPC)
// to the legacy in-process LiveCounterHub, or to committed database state
// when the caller explicitly requests mode=committed.
type LiveCountersHandler struct {
	Hub *service.LiveCounterHub
	Query *service.QueryService
	PollInterval time.Duration
}

func (h *LiveCountersHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		http.Error(w, "tenant_id is required", http.StatusBadRequest)
		return
	}

	if r.URL.Query().Get("mode") == "committed" {
		h.serveCommittedCount(w, r, tenantID)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsubscribe := h.Hub.Subscribe(tenantID)
	defer unsubscribe()

	send := func(count int64) bool {
		if !liveAdminAllowed(r.Context()) { return false }
		b, _ := json.Marshal(map[string]int64{"count": count})
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send(h.Hub.Snapshot(tenantID)) {
		return
	}

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case count := <-ch:
			if !send(count) {
				return
			}
		}
	}
}


// Committed counts are replacement snapshots of currently retained raw events,
// not counts of admissions or an exactly-once notification log. Reuse the
// existing tenant-scoped query budget, including PostgreSQL RLS handling.
func (h *LiveCountersHandler) serveCommittedCount(w http.ResponseWriter, r *http.Request, tenantID string) {
	if h.Query == nil {
		http.Error(w, "committed counters unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ctx := r.Context()
	read := func() (int64, error) {
		work, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return h.Query.CountContext(work, service.EventFilter{TenantID:tenantID})
	}
	previous, err := read()
	if err != nil {
		http.Error(w, "committed counters unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Eye-Live-Mode", "committed-count-v1")
	controller := http.NewResponseController(w)
	write := func(message string) bool {
		if !liveAdminAllowed(ctx) { return false }
		err := controller.SetWriteDeadline(time.Now().Add(5*time.Second))
		if err != nil && !errors.Is(err, http.ErrNotSupported) { return false }
		if _, err := fmt.Fprint(w, message); err != nil { return false }
		if err := controller.Flush(); err != nil { return false }
		_ = controller.SetWriteDeadline(time.Time{})
		return true
	}
	send := func(count int64) bool {
		return write(fmt.Sprintf("data: {\"count\":%d}\n\n", count))
	}
	if !send(previous) { return }
	interval := h.PollInterval
	if interval <= 0 { interval = 2*time.Second }
	poll := time.NewTicker(interval)
	defer poll.Stop()
	heartbeat := time.NewTicker(15*time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if !write(": heartbeat\n\n") { return }
		case <-poll.C:
			count, err := read()
			if err != nil { return }
			if count == previous { continue }
			if !send(count) { return }
			previous = count
		}
	}
}
