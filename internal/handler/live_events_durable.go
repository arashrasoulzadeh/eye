package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

const durableEventPageSize = 50
const durableEventCursorVersion = 2
var durableEventReadSlots = make(chan struct{}, 16)

// A cursor belongs to one tenant/session and refers to a committed sequence,
// never a client timestamp. It is an opaque resume position, not authorization.
type durableEventCursor struct {
	Version int `json:"v"`
	Tenant string `json:"t"`
	Session string `json:"s"`
	Sequence int64 `json:"n"`
	Revision string `json:"r,omitempty"`
	From int64 `json:"from,omitempty"`
	To int64 `json:"to,omitempty"`
}

func encodeDurableEventCursor(c durableEventCursor) string {
	data, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(data)
}

func parseDurableEventCursor(raw, tenant, session string, from, to int64) (durableEventCursor, error) {
	var cursor durableEventCursor
	if len(raw) > 4096 { return cursor, errors.New("invalid live cursor") }
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil { return cursor, errors.New("invalid live cursor") }
	if err := json.Unmarshal(data, &cursor); err != nil || (cursor.Version != 1 && cursor.Version != durableEventCursorVersion) || cursor.Tenant != tenant || cursor.Session != session || cursor.Sequence < 0 {
		return cursor, errors.New("invalid live cursor")
	}
	if cursor.Version == durableEventCursorVersion && (cursor.From != from || cursor.To != to) { return cursor, errors.New("live cursor filter mismatch") }
	return cursor, nil
}

type durableEventPage struct {
	count int64
	found bool
	rows []model.Event
	revision string
	revisionChanged bool
}

func (h *LiveEventsHandler) durablePage(ctx context.Context, tenant, session string, after *int64) (durableEventPage, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	select {
	case durableEventReadSlots <- struct{}{}: defer func(){ <-durableEventReadSlots }()
	case <-ctx.Done(): return durableEventPage{}, ctx.Err()
	}
	db := h.DB.WithContext(ctx)
	readRevision := func() (string, error) {
		var row model.LiveCacheRevision
		err := db.Where("id = ?", 1).Find(&row).Error
		return row.Revision, err
	}
	before, err := readRevision()
	if err != nil { return durableEventPage{},err }
	page := durableEventPage{revision:before}
	var state model.Session
	err = db.Select("event_count").Where("id = ? AND tenant_id = ?",session,tenant).Take(&state).Error
	if err != nil && !errors.Is(err,gorm.ErrRecordNotFound) { return durableEventPage{},err }
	if err == nil {
		page.count, page.found = state.EventCount, true
		if after != nil && *after < page.count {
			// Bound the query by the observed committed counter. Later commits
			// cannot move the cursor until the next page.
			err = db.Where("tenant_id = ? AND session_id = ? AND live_sequence > ? AND live_sequence <= ?",tenant,session,*after,page.count).
				Order("live_sequence ASC").Limit(durableEventPageSize).Find(&page.rows).Error
			if err != nil { return durableEventPage{},err }
		}
	}
	// The erasure revision is replaced in the same transaction as data
	// deletion. If it changed during these reads, discard the entire page.
	end, err := readRevision()
	if err != nil { return durableEventPage{},err }
	page.revisionChanged = before != end
	return page,nil
}

func (h *LiveEventsHandler) serveDurableEvents(w http.ResponseWriter, r *http.Request, session string) {
	tenant := r.URL.Query().Get("tenant_id")
	if tenant == "" || len(tenant) > 512 || len(session) > 512 {
		http.Error(w,"tenant_id and session_id are required",http.StatusBadRequest)
		return
	}
	if h.DB == nil {
		http.Error(w,"durable live events unavailable",http.StatusServiceUnavailable)
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		http.Error(w,"streaming unsupported",http.StatusInternalServerError)
		return
	}
	var from, to int64
	for _, filter := range []struct{ key string; value *int64 }{{"from_ts",&from},{"to_ts",&to}} {
		if raw := r.URL.Query().Get(filter.key); raw != "" {
			value,err := strconv.ParseInt(raw,10,64)
			if err != nil { http.Error(w,"invalid time filter",http.StatusBadRequest);return }
			*filter.value = value
		}
	}
	if from != 0 && to != 0 && from > to { http.Error(w,"invalid time filter",http.StatusBadRequest);return }
	cursor := durableEventCursor{Version:durableEventCursorVersion,Tenant:tenant,Session:session,From:from,To:to}
	raw := r.Header.Get("Last-Event-ID")
	if raw == "" { raw = r.URL.Query().Get("after") }
	var after *int64
	if raw != "" {
		var err error
		cursor,err = parseDurableEventCursor(raw,tenant,session,from,to)
		if err != nil { http.Error(w,"invalid live cursor",http.StatusBadRequest);return }
		after = &cursor.Sequence
	}
	ctx := r.Context()
	page,err := h.durablePage(ctx,tenant,session,after)
	if err != nil { http.Error(w,"durable live events unavailable",http.StatusServiceUnavailable);return }
	if !page.found && after == nil {
		w.Header().Set("X-Eye-Live-Mode","durable-events-v1")
		w.Header().Set("X-Eye-Live-Checkpoint-Version",strconv.Itoa(durableEventCursorVersion))
		http.Error(w,"session not found",http.StatusNotFound);return
	}
	if after == nil { cursor.Sequence = page.count; cursor.Revision = page.revision }

	w.Header().Set("Content-Type","text/event-stream")
	w.Header().Set("Cache-Control","no-cache")
	w.Header().Set("X-Accel-Buffering","no")
	w.Header().Set("X-Eye-Live-Mode","durable-events-v1")
	w.Header().Set("X-Eye-Live-Checkpoint-Version",strconv.Itoa(durableEventCursorVersion))
	controller := http.NewResponseController(w)
	write := func(message string) bool {
		if !liveAdminAllowed(ctx) { return false }
		err := controller.SetWriteDeadline(time.Now().Add(5*time.Second))
		if err != nil && !errors.Is(err,http.ErrNotSupported) { return false }
		if _,err := fmt.Fprint(w,message);err != nil { return false }
		if err := controller.Flush();err != nil { return false }
		_ = controller.SetWriteDeadline(time.Time{})
		return true
	}
	reset := func(reason string) {
		// Do not acknowledge a missing sequence: the client must reload
		// its history and explicitly start a new tail without the cursor.
		_ = write(fmt.Sprintf("event: reset-required\ndata: {\"reason\":%q,\"events\":[]}\n\n",reason))
	}
	send := func(rows []model.Event) bool {
		filtered := make([]model.Event,0,len(rows))
		for _,row := range rows {
			if (from == 0 || row.ClientTS >= from) && (to == 0 || row.ClientTS <= to) { filtered = append(filtered,row) }
		}
		data,err := json.Marshal(map[string]any{"events":attachEventTags(ctx,h.Intelligence,filtered)})
		if err != nil { return false }
		return write("id: "+encodeDurableEventCursor(cursor)+"\ndata: "+string(data)+"\n\n")
	}

	interval := h.PollInterval
	if interval <= 0 { interval = time.Second }
	heartbeat := time.NewTicker(15*time.Second)
	defer heartbeat.Stop()
	first := true
	for {
		if !page.found { reset("session_unavailable");return }
		if page.revisionChanged || cursor.Version != durableEventCursorVersion || cursor.Revision != page.revision || page.count < cursor.Sequence || (page.count > cursor.Sequence && len(page.rows) == 0) {
			reset("checkpoint_unavailable");return
		}
		for i,row := range page.rows {
			if row.LiveSequence != cursor.Sequence+int64(i)+1 {
				reset("checkpoint_unavailable");return
			}
		}
		if len(page.rows) != 0 {
			cursor.Sequence = page.rows[len(page.rows)-1].LiveSequence
			if !send(page.rows) { return }
		} else if first {
			if !send([]model.Event{}) { return }
		}
		first = false
		delay := interval
		if len(page.rows) == durableEventPageSize { delay = 25*time.Millisecond }
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done(): timer.Stop();return
		case <-heartbeat.C:
			timer.Stop()
			if !write(": heartbeat\n\n") { return }
		case <-timer.C:
		}
		page,err = h.durablePage(ctx,tenant,session,&cursor.Sequence)
		if err != nil { return }
	}
}
