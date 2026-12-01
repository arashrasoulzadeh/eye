package service

import (
	"sync"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

// LiveSessionHub tracks per-session event count, last seen, and events,
// broadcasting updates to subscribers. It's plain in-memory state, scoped to
// one server process — fine for a single-node dev deployment.
type LiveSessionHub struct {
	// lifecycle spans database commit and in-process publication. Erasure
	// takes the write lock until committed data has been evicted.
	lifecycle sync.RWMutex
	// Revision state is protected by lifecycle's exclusive lock.
	revisionKnown bool
	observedRevision string
	mu         sync.Mutex
	sessions   map[string]*model.Session
	events     map[string][]*model.Event
	subs       map[string][]chan *model.Session
	eventSubs  map[string][]chan []*model.Event
}

func NewLiveSessionHub() *LiveSessionHub {
	return &LiveSessionHub{
		sessions:  make(map[string]*model.Session),
		events:    make(map[string][]*model.Event),
		subs:      make(map[string][]chan *model.Session),
		eventSubs: make(map[string][]chan []*model.Event),
	}
}

// Update updates the session's EventCount and LastSeen, then notifies
// subscribers. A subscriber channel that's momentarily full (consumer lag)
// drops this update rather than blocking ingestion — subscribers should
// read Snapshot for the authoritative current value.
func (h *LiveSessionHub) Update(session *model.Session) {
	h.mu.Lock()
	h.sessions[session.ID] = session
	defer h.mu.Unlock()
	subs := h.subs[session.ID]

	for _, ch := range subs {
		select {
		case ch <- session:
		default:
		}
	}
}

// AddEvent adds an event to the session's event log and notifies event subscribers.
func (h *LiveSessionHub) AddEvent(sessionID string, event *model.Event) {
	h.mu.Lock()
	// Keep last 100 events per session
	evs := h.events[sessionID]
	evs = append(evs, event)
	if len(evs) > 100 {
		evs = evs[len(evs)-100:]
	}
	h.events[sessionID] = evs
	defer h.mu.Unlock()
	eventSubs := h.eventSubs[sessionID]

	for _, ch := range eventSubs {
		select {
		case ch <- []*model.Event{event}:
		default:
		}
	}
}

// Snapshot returns sessionID's current session (nil if never updated).
func (h *LiveSessionHub) Snapshot(sessionID string) *model.Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[sessionID]
}

// EventSnapshot returns the last n events for a session.
func (h *LiveSessionHub) EventSnapshot(sessionID string, n int) []*model.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	evs := h.events[sessionID]
	if n <= 0 { return nil }
	if len(evs) > n {
		return append([]*model.Event(nil), evs[len(evs)-n:]...)
	}
	return append([]*model.Event(nil), evs...)
}

// Subscribe registers a channel that receives the updated session after every
// Update for sessionID. Call the returned unsubscribe func (e.g. via
// defer) once done, typically when the SSE stream's context is canceled.
func (h *LiveSessionHub) Subscribe(sessionID string) (chan *model.Session, func()) {
	ch := make(chan *model.Session, 8)
	h.mu.Lock()
	h.subs[sessionID] = append(h.subs[sessionID], ch)
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		subs := h.subs[sessionID]
		for i, c := range subs {
			if c == ch {
				subs = append(subs[:i], subs[i+1:]...)
				if len(subs) == 0 { delete(h.subs, sessionID) } else { h.subs[sessionID] = subs }
				break
			}
		}
	}
	return ch, unsubscribe
}

// SubscribeEvents registers a channel that receives new events after every
// AddEvent for sessionID. Call the returned unsubscribe func when done.
func (h *LiveSessionHub) SubscribeEvents(sessionID string) (chan []*model.Event, func()) {
	ch := make(chan []*model.Event, 8)
	h.mu.Lock()
	h.eventSubs[sessionID] = append(h.eventSubs[sessionID], ch)
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		subs := h.eventSubs[sessionID]
		for i, c := range subs {
			if c == ch {
				subs = append(subs[:i], subs[i+1:]...)
				if len(subs) == 0 { delete(h.eventSubs, sessionID) } else { h.eventSubs[sessionID] = subs }
				break
			}
		}
	}
	return ch, unsubscribe
}

// lockPublication protects a database writer until it has published committed
// updates. A nil hub keeps non-live callers unchanged.
func (h *LiveSessionHub) lockPublication() func() {
	if h == nil { return func() {} }
	h.lifecycle.RLock()
	return h.lifecycle.RUnlock
}

func (h *LiveSessionHub) lockErasure() func() {
	if h == nil { return func() {} }
	h.lifecycle.Lock()
	return h.lifecycle.Unlock
}

// forgetSession is called after successful erasure while lifecycle is held
// exclusively. Drain buffered messages before closing channels; sends and
// channel closure are serialized by mu, not by network writes.
func (h *LiveSessionHub) forgetSession(sessionID string) {
	if h == nil { return }
	h.mu.Lock()
	defer h.mu.Unlock()
	h.forgetSessionLocked(sessionID)
}

func drainAndClose[T any](ch chan T) {
	for {
		select {
		case <-ch:
		default:
			close(ch)
			return
		}
	}
}

func (h *LiveSessionHub) forgetSessionLocked(sessionID string) {
	delete(h.sessions, sessionID)
	delete(h.events, sessionID)
	for _, ch := range h.subs[sessionID] { drainAndClose(ch) }
	for _, ch := range h.eventSubs[sessionID] { drainAndClose(ch) }
	delete(h.subs, sessionID)
	delete(h.eventSubs, sessionID)
}

// forgetTenant clears cached sessions/events for the target tenant only.
// A subscriber to a never-tracked session has no cached data to erase.
func (h *LiveSessionHub) forgetTenant(tenantID string) {
	if h == nil { return }
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make(map[string]bool)
	for id, session := range h.sessions {
		if session != nil && session.TenantID == tenantID { ids[id] = true }
	}
	for id, events := range h.events {
		for _, event := range events {
			if event != nil && event.TenantID == tenantID { ids[id] = true; break }
		}
	}
	for id := range ids { h.forgetSessionLocked(id) }
}
