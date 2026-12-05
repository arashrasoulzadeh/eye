package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

// LiveSessionHandler serves a Server-Sent Events stream of a session's
// running event count and last seen, bridging the browser (which can't speak
// gRPC) to committed session state. Embedded callers without a DB can
// still use the legacy process-local hub.
type LiveSessionHandler struct {
	Hub *service.LiveSessionHub
	// DB enables committed snapshot delivery across replicas. The legacy hub
	// remains available to embedded callers without a database.
	DB *gorm.DB
	PollInterval time.Duration
}

func (h *LiveSessionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}

	if h.DB != nil {
		h.serveCommitted(w, r, sessionID)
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

	ch, unsubscribe := h.Hub.Subscribe(sessionID)
	defer unsubscribe()

	send := func(sess *model.Session) bool {
		if !liveAdminAllowed(r.Context()) { return false }
		b, _ := json.Marshal(map[string]any{
			"event_count": sess.EventCount,
			"last_seen":   sess.LastSeen,
		})
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	snapshot := h.Hub.Snapshot(sessionID)
	if snapshot == nil {
		// Session not yet tracked — send zeros
		if !send(&model.Session{EventCount: 0}) {
			return
		}
	} else if !send(snapshot) {
		return
	}

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case sess, ok := <-ch:
			if !ok { return }
			if !send(sess) {
				return
			}
		}
	}
}

// Bound simultaneous database reads across session streams in each process.
var liveSessionReadSlots = make(chan struct{}, 16)

type committedSessionSnapshot struct {
	EventCount int64 `json:"event_count"`
	LastSeen time.Time `json:"last_seen"`
}

func (h *LiveSessionHandler) readCommitted(ctx context.Context, tenantID, sessionID string) (committedSessionSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	select {
	case liveSessionReadSlots <- struct{}{}:
		defer func(){ <-liveSessionReadSlots }()
	case <-ctx.Done():
		return committedSessionSnapshot{}, ctx.Err()
	}
	var row model.Session
	query := h.DB.WithContext(ctx).Select("event_count", "last_seen").Where("id = ?", sessionID)
	if tenantID != "" {
		query = query.Where("tenant_id = ?", tenantID)
	}
	err := query.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Missing, erased and out-of-scope sessions are indistinguishable.
		return committedSessionSnapshot{}, nil
	}
	if err != nil {
		return committedSessionSnapshot{}, err
	}
	return committedSessionSnapshot{EventCount: row.EventCount, LastSeen: row.LastSeen.UTC()}, nil
}

// serveCommitted deliberately coalesces intermediate changes. Reconnecting
// always replaces the client's state with the latest committed snapshot,
// rather than replaying an unbounded in-memory notification backlog.
func (h *LiveSessionHandler) serveCommitted(w http.ResponseWriter, r *http.Request, sessionID string) {
	if _, ok := w.(http.Flusher); !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ctx := r.Context()
	tenantID := r.URL.Query().Get("tenant_id")
	previous, err := h.readCommitted(ctx, tenantID, sessionID)
	if err != nil {
		http.Error(w, "live session unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Eye-Live-Mode", "snapshot-v1")

	controller := http.NewResponseController(w)
	write := func(message string) bool {
		if !liveAdminAllowed(ctx) { return false }
		err := controller.SetWriteDeadline(time.Now().Add(5*time.Second))
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			return false
		}
		if _, err := fmt.Fprint(w, message); err != nil {
			return false
		}
		if err := controller.Flush(); err != nil {
			return false
		}
		_ = controller.SetWriteDeadline(time.Time{})
		return true
	}
	send := func(snapshot committedSessionSnapshot) bool {
		data, err := json.Marshal(snapshot)
		return err == nil && write("data: "+string(data)+"\n\n")
	}
	if !send(previous) { return }
	interval := h.PollInterval
	if interval <= 0 { interval = time.Second }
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
			current, err := h.readCommitted(ctx, tenantID, sessionID)
			if err != nil { return } // reconnect; never fabricate a zero on read failure
			if current.EventCount == previous.EventCount && current.LastSeen.Equal(previous.LastSeen) { continue }
			if !send(current) { return }
			previous = current
		}
	}
}
