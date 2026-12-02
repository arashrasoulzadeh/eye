package eyesdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestReceiptRetryAfterAcrossFlushes(t *testing.T) {
	for _, lookup := range []string{"valid", "malformed", "permanent"} {
		t.Run(lookup, func(t *testing.T) {
			var mu sync.Mutex
			admissions := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == "/ingest" {
					admissions++
					w.Header().Set("Retry-After", "120")
					w.WriteHeader(http.StatusTooManyRequests)
					return
				}
				switch lookup {
				case "valid":
					_, _ = w.Write([]byte(`{"admitted_event_ids":[]}`))
				case "malformed":
					_, _ = w.Write([]byte(`{}`))
				case "permanent":
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			c := NewClient(Options{Endpoint: server.URL, ReceiptAwareFlush: true, ReceiptMaxAttempts: 1, FlushInterval: -1})
			defer c.Close()
			c.buffer = []Event{{EventID: "a", SessionID: "s"}}
			if err := c.Flush(context.Background()); err == nil {
				t.Fatal("expected unresolved admission")
			}
			var deferred *ReceiptRetryDeferredError
			if err := c.Flush(context.Background()); !errors.As(err, &deferred) || !deferred.NotBefore.After(time.Now()) {
				t.Fatalf("second flush should defer without network: %v", err)
			}
			if c.BufferLen() != 1 {
				t.Fatal("deferred event lost")
			}
			mu.Lock()
			defer mu.Unlock()
			if admissions != 1 {
				t.Fatalf("admissions=%d want 1", admissions)
			}
		})
	}
}

func TestReceiptRetryAfterStopsLaterChunks(t *testing.T) {
	var mu sync.Mutex
	var admissions []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body struct{ Events []Event `json:"events"` }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/ingest" {
			admissions = append(admissions, body.Events[0].EventID)
			if len(admissions) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(429)
				return
			}
			_, _ = w.Write([]byte(`{"accepted":1,"rejected":0}`))
			return
		}
		_, _ = w.Write([]byte(`{"admitted_event_ids":["a"]}`))
	}))
	defer server.Close()
	c := NewClient(Options{Endpoint: server.URL, ReceiptAwareFlush: true, FlushInterval: -1})
	defer c.Close()
	c.buffer = []Event{{EventID: "a", SessionID: "first"}, {EventID: "b", SessionID: "second"}}
	var deferred *ReceiptRetryDeferredError
	if err := c.Flush(context.Background()); !errors.As(err, &deferred) {
		t.Fatalf("later chunk must defer: %v", err)
	}
	if got := c.PeekBuffer(); len(got) != 1 || got[0].EventID != "b" {
		t.Fatalf("incorrect remaining events: %+v", got)
	}
	time.Sleep(time.Until(deferred.NotBefore))
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(admissions) != 2 || admissions[0] != "a" || admissions[1] != "b" || c.BufferLen() != 0 {
		t.Fatalf("unexpected admissions=%v pending=%d", admissions, c.BufferLen())
	}
}

func TestReceiptFlushSerializesManualAndThresholdFlush(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	var mu sync.Mutex
	var names []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Events []Event `json:"events"` }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		for _, e := range body.Events { names = append(names, e.EventName) }
		first := len(names) == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		_, _ = w.Write([]byte(`{"accepted":1,"rejected":0}`))
	}))
	defer server.Close()
	defer unblock()
	c := NewClient(Options{Endpoint: server.URL, ReceiptAwareFlush: true, FlushInterval: -1, BatchSize: 1})
	defer c.Close()
	c.SetSessionID("s")
	if err := c.Track("first", nil, nil); err != nil { t.Fatal(err) }
	select {
	case <-started:
	case <-time.After(5*time.Second):
		t.Fatal("threshold flush did not start")
	}
	if err := c.Track("second", nil, nil); err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.Flush(ctx); !errors.Is(err, ErrReceiptFlushInProgress) {
		t.Fatalf("overlapping manual flush: %v", err)
	}
	if c.BufferLen() != 1 { t.Fatal("second event detached during in-flight flush") }
	unblock()
	deadline := time.Now().Add(5*time.Second)
	for {
		err := c.Flush(context.Background())
		if !errors.Is(err, ErrReceiptFlushInProgress) {
			if err != nil { t.Fatal(err) }
			break
		}
		if time.Now().After(deadline) { t.Fatal("first flush did not finish") }
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(names) != 2 || names[0] != "first" || names[1] != "second" {
		t.Fatalf("admission order: %v", names)
	}
}
