// Package eyesdk is a Go port of web-sdk's EyeClient: session management,
// a bounded ring buffer, and size/time-threshold flush batching against the
// eye collector's /sessions and /ingest REST endpoints.
package eyesdk

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"
)

// Event mirrors web-sdk's Event shape (camelCase JSON fields match the TS SDK;
// the server's /ingest handler accepts arbitrary map[string]any per event, so
// field names here are chosen to match what IngestService expects via JSON tags).
type Event struct {
	EventID   string         `json:"event_id"`
	SessionID string         `json:"session_id"`
	EventName string         `json:"event_name"`
	ClientTS  int64          `json:"client_ts"`
	Payload   map[string]any `json:"payload"`
	Dims      map[string]any `json:"dims"`
}

// Options configures a Client. MaxBufferSize/BatchSize/FlushInterval default
// to the same values as web-sdk's EyeClient (1000 / 20 / 5s).
type Options struct {
	Endpoint      string
	APIKey        string
	TenantID      string
	MaxBufferSize int
	BatchSize     int
	FlushInterval time.Duration
	HTTPClient    *http.Client
	// DisableDeviceInfo omits all client-supplied platform metadata.
	DisableDeviceInfo bool
	// IncludeHostname explicitly opts into sending the machine hostname.
	IncludeHostname bool
	// ReceiptAwareFlush retains unconfirmed events after partial or ambiguous
	// admission. Requires the API server's /ingest/receipts endpoint.
	ReceiptAwareFlush bool
	// ReceiptMaxAttempts bounds admission attempts per chunk (1 by default,
	// capped at 5). Only used with ReceiptAwareFlush.
	ReceiptMaxAttempts int
	// Debug, when true, logs verbose info for Track/Flush/session lifecycle
	// (via Go's standard "log" package) and validates each tracked event's
	// shape (missing name, nil payload) instead of silently buffering it —
	// mirrors web-sdk's debug option for cross-SDK parity.
	Debug bool
	// Logger is used for debug output when Debug is true; defaults to
	// log.Default() if nil. Exposed so tests can capture output.
	Logger *log.Logger
}

const (
	defaultMaxBufferSize = 1000
	defaultBatchSize     = 20
	defaultFlushInterval = 5 * time.Second
)

// Client is a bounded, batching event buffer with a background flush timer.
type Client struct {
	opts Options
	http *http.Client

	mu        sync.Mutex
	// In-memory flushes must not overlap. The advisory deadline is protected by mu.
	receiptFlushMu sync.Mutex
	receiptNotBefore time.Time
	buffer    []Event
	sessionID string
	userID    string
	traits    map[string]any

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// SDK requests carry tenant credentials and may contain events. Never follow
// redirects, even within the same origin: a redirected POST may change method
// or admit to an unintended route. Copy the supplied client so its own users
// retain their redirect policy, timeout, transport and connection pool.
func noSDKRedirects(client *http.Client) *http.Client {
	if client == nil { client = http.DefaultClient }
	copy := *client
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}

// NewClient constructs a Client and starts its background flush timer
// (unless FlushInterval is 0, which disables it, matching web-sdk's EyeClient).
func NewClient(opts Options) *Client {
	if opts.MaxBufferSize <= 0 {
		opts.MaxBufferSize = defaultMaxBufferSize
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultBatchSize
	}
	if opts.FlushInterval == 0 {
		opts.FlushInterval = defaultFlushInterval
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = http.DefaultClient
	}
	if opts.Debug && opts.Logger == nil {
		opts.Logger = log.Default()
	}
	c := &Client{
		opts:   opts,
		http:   noSDKRedirects(opts.HTTPClient),
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
	if opts.FlushInterval > 0 {
		go c.flushLoop()
	} else {
		close(c.doneCh)
	}
	return c
}

// Close stops the background flush timer. It does not flush remaining events.
func (c *Client) Close() {
	c.stopOnce.Do(func() { close(c.stopCh) })
	<-c.doneCh
}

func (c *Client) flushLoop() {
	defer close(c.doneCh)
	t := time.NewTicker(c.opts.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-c.stopCh:
			return
		case <-t.C:
			_ = c.Flush(context.Background())
		}
	}
}

// EnsureSession returns the current session id, creating one via POST
// /sessions if none exists yet (no persistence across process restarts —
// unlike web-sdk's localStorage, a Go process has no equivalent default
// store; callers that need persistence can seed SessionID themselves).
func (c *Client) EnsureSession(ctx context.Context) (string, error) {
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	if sid != "" {
		return sid, nil
	}

	// User-Agent and client IP are captured server-side from the request
	// itself (see SessionsHandler) — nothing to send for those here. The
	// "device" field carries what a Go process can report about itself
	// that the server genuinely can't derive, the Go-appropriate analog of
	// web-sdk's browser device info (screen size, platform, etc.).
	body, _ := json.Marshal(map[string]any{"tenant_id": c.opts.TenantID, "device": serverDeviceInfo(c.opts.DisableDeviceInfo, c.opts.IncludeHostname)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.Endpoint+"/sessions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", c.opts.APIKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("eyesdk: create session failed: %s", resp.Status)
	}
	var out struct {
		ID string `json:"ID"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}

	c.mu.Lock()
	c.sessionID = out.ID
	c.mu.Unlock()
	return out.ID, nil
}

// SetSessionID lets a caller seed/restore a session id instead of creating a
// new one (the Go equivalent of web-sdk reading its id back out of localStorage).
func (c *Client) SetSessionID(id string) {
	c.mu.Lock()
	c.sessionID = id
	c.mu.Unlock()
}

// Identify records a user identity + traits that get merged into every
// subsequent Track() call's dims (as user_id/<trait keys>) until the next
// Identify call or process restart — the Go port of the CDN script's
// Eye.identify(), for cross-SDK parity. Not DOM-based (Go has no DOM): this
// is the one auto-enrichment concept that actually carries over server-side.
func (c *Client) Identify(userID string, traits map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.userID = userID
	c.traits = traits
}

func (c *Client) withIdentity(dims map[string]any) map[string]any {
	if c.userID == "" {
		return dims
	}
	out := make(map[string]any, len(dims)+len(c.traits)+1)
	for k, v := range dims {
		out[k] = v
	}
	for k, v := range c.traits {
		out[k] = v
	}
	out["user_id"] = c.userID
	return out
}

// serverDeviceInfo reports what this Go process can say about itself — os,
// arch, optional hostname — the server-context equivalent of web-sdk's browser
// device info (which reports screen size, platform, timezone, etc.: things
// the server can't derive from the request, same reasoning here).
func serverDeviceInfo(disabled, includeHostname bool) map[string]any {
	if disabled { return map[string]any{} }
	info := map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH}
	if includeHostname {
		if host, err := os.Hostname(); err == nil { info["hostname"] = host }
	}
	return info
}

func randomEventID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Track buffers an event. If the buffer is at MaxBufferSize, the oldest event
// is dropped (ring buffer). If BatchSize > 0 and the buffer reaches it, a
// background flush is triggered (errors are swallowed; the events remain
// buffered for the next attempt — same best-effort semantics as web-sdk).
func (c *Client) Track(name string, payload, dims map[string]any) error {
	if c.opts.Debug {
		if name == "" {
			c.opts.Logger.Printf("[eye] invalid event: name is empty")
			return fmt.Errorf("eyesdk: invalid event: name is empty")
		}
		if payload != nil {
			if _, err := json.Marshal(payload); err != nil {
				c.opts.Logger.Printf("[eye] invalid event: payload is not JSON-serializable: %v", err)
				return fmt.Errorf("eyesdk: invalid event: payload is not JSON-serializable: %w", err)
			}
		}
		c.opts.Logger.Printf("[eye] track name=%s", name)
	}
	c.mu.Lock()
	sid := c.sessionID
	if sid == "" {
		c.mu.Unlock()
		return fmt.Errorf("eyesdk: call EnsureSession first")
	}
	ev := Event{
		EventID:   randomEventID(),
		SessionID: sid,
		EventName: name,
		ClientTS:  time.Now().UnixMilli(),
		Payload:   payload,
		Dims:      c.withIdentity(dims),
	}
	// JSON marshaling may invoke user code. Normalize outside the client lock
	// in both delivery modes; the event identity is already captured.
	c.mu.Unlock()
	var err error
	ev.Payload, err = snapshotReceiptMap(ev.Payload)
	if err != nil { return fmt.Errorf("eyesdk: invalid event payload: %w", err) }
	ev.Dims, err = snapshotReceiptMap(ev.Dims)
	if err != nil { return fmt.Errorf("eyesdk: invalid event dimensions: %w", err) }
	c.mu.Lock()
	if len(c.buffer) >= c.opts.MaxBufferSize {
		c.buffer = c.buffer[1:]
	}
	c.buffer = append(c.buffer, ev)
	shouldFlush := c.opts.BatchSize > 0 && len(c.buffer) >= c.opts.BatchSize
	if c.opts.ReceiptAwareFlush && time.Now().Before(c.receiptNotBefore) {
		shouldFlush = false
	}
	c.mu.Unlock()

	if shouldFlush && c.receiptFlushMu.TryLock() {
		// Reserve before launching so high-rate Track calls cannot accumulate
		// goroutines or detach newer events during an active admission.
		go func() {
			defer c.receiptFlushMu.Unlock()
			_ = c.flush(context.Background())
		}()
	}
	return nil
}

// Flush POSTs all currently-buffered events to /ingest and clears the
// buffer on success. A no-op when the buffer is empty.
func (c *Client) Flush(ctx context.Context) error {
	if err := ctx.Err(); err != nil { return err }
	if !c.receiptFlushMu.TryLock() {
		if c.opts.ReceiptAwareFlush { return ErrReceiptFlushInProgress }
		return ErrFlushInProgress
	}
	defer c.receiptFlushMu.Unlock()
	return c.flush(ctx)
}

func (c *Client) flush(ctx context.Context) error {
	c.mu.Lock()
	if len(c.buffer) == 0 {
		c.mu.Unlock()
		if c.opts.Debug {
			c.opts.Logger.Printf("[eye] flush skipped: buffer empty")
		}
		return nil
	}
	if c.opts.ReceiptAwareFlush {
		if err := ctx.Err(); err != nil { c.mu.Unlock(); return err }
		if time.Now().Before(c.receiptNotBefore) {
			err := &ReceiptRetryDeferredError{NotBefore: c.receiptNotBefore}
			c.mu.Unlock()
			return err
		}
	}
	events := c.buffer
	c.buffer = nil
	c.mu.Unlock()
	if c.opts.Debug {
		c.opts.Logger.Printf("[eye] flushing %d events", len(events))
	}

	if c.opts.ReceiptAwareFlush {
		return c.flushWithReceipts(ctx, events)
	}
	body, err := json.Marshal(map[string]any{"events": events})
	if err != nil {
		c.requeue(events)
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.Endpoint+"/ingest", bytes.NewReader(body))
	if err != nil {
		c.requeue(events)
		return err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", c.opts.APIKey)

	resp, err := c.http.Do(req)
	if err != nil {
		c.requeue(events)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		c.requeue(events)
		return fmt.Errorf("eyesdk: flush failed: %s", resp.Status)
	}
	return nil
}

// requeue puts events back at the front of the buffer after a failed flush,
// trimmed to MaxBufferSize if needed.
func (c *Client) requeue(events []Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.buffer = append(events, c.buffer...)
	if over := len(c.buffer) - c.opts.MaxBufferSize; over > 0 {
		c.buffer = c.buffer[over:]
	}
}

// BufferLen reports the current number of buffered (unflushed) events.
func (c *Client) BufferLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.buffer)
}

// PeekBuffer returns a copy of the currently buffered events, for tests and
// diagnostics (e.g. cross-SDK parity checks against web-sdk's EyeClient).
func (c *Client) PeekBuffer() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Event, len(c.buffer))
	copy(out, c.buffer)
	for i := range out {
		out[i].Payload = cloneReceiptMap(out[i].Payload)
		out[i].Dims = cloneReceiptMap(out[i].Dims)
	}
	return out
}
