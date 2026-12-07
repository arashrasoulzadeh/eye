# Go SDK Documentation

Server-side Go client with API parity to the Web SDK.

## Installation

```bash
go get github.com/arashrasoulzadeh/eye/sdk-go
```

## Quick Start

```go
package main

import (
    "context"
    "log"
    "github.com/arashrasoulzadeh/eye/sdk-go"
)

func main() {
    client := eyesdk.NewClient(eyesdk.Options{
        Endpoint: "http://localhost:8080",
        APIKey:   "tenant-api-key",
        TenantID: "my-tenant",
        Debug:    true,
    })
    defer client.Close()

    // Create/reuse session
    sessionID, err := client.EnsureSession(context.Background())
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("Session: %s", sessionID)

    // Track events
    client.Track("purchase", map[string]any{
        "amount": 99.99,
        "currency": "USD",
    }, map[string]any{
        "plan": "pro",
    })

    // Identify user (adds user_id to subsequent events)
    client.Identify("user-123", map[string]any{
        "email": "user@example.com",
        "plan": "pro",
    })

    // Manual flush
    if err := client.Flush(context.Background()); err != nil {
        log.Printf("Flush error: %v", err)
    }
}
```

## Options

```go
type Options struct {
    Endpoint      string        // Required for flush
    APIKey        string        // Required for flush
    TenantID      string        // Required
    MaxBufferSize int           // Default: 1000
    BatchSize     int           // Default: 20
    FlushInterval time.Duration // Default: 5s (0 = disabled)
    HTTPClient    *http.Client  // Default: http.DefaultClient
    DisableDeviceInfo bool      // Omit client platform metadata
    IncludeHostname bool        // Explicit hostname opt-in
    Debug         bool          // Enable logging
    Logger        *log.Logger   // Custom logger (default: log.Default())
}
```

## Methods

### `NewClient(opts Options) *Client`
Creates client and starts background flush timer (if `FlushInterval > 0`).

### `EnsureSession(ctx) (string, error)`
Creates session via `POST /sessions` if none exists. Returns session ID.
- Sends server device info: `{ "os": "linux", "arch": "amd64" }` by default; `IncludeHostname: true` opts into hostname collection; `DisableDeviceInfo: true` omits all client device fields (takes precedence)
- No localStorage equivalent - call `SetSessionID()` to restore

### `SetSessionID(id string)`
Seeds/restores session ID (equivalent to reading from localStorage in web SDK).

### `Identify(userID string, traits map[string]any)`
Records user identity. Merges `user_id` and traits into subsequent event `dims`.

### `Track(name string, payload, dims map[string]any) error`
Buffers event. Ring buffer drops oldest at `MaxBufferSize`.
Auto-flushes in background when `BatchSize` reached.

### `Flush(ctx) error`
Posts buffered events to `/ingest`. Clears buffer on success.
Re-queues on failure (trimmed to `MaxBufferSize`).

### `Close()`
Stops background flush timer. Does NOT flush remaining events.

### `BufferLen() int`
Current buffered event count.

### `PeekBuffer() []Event`
Copy of buffered events (for testing/diagnostics).

## Event Structure

```go
type Event struct {
    EventID   string         `json:"event_id"`
    SessionID string         `json:"session_id"`
    EventName string         `json:"event_name"`
    ClientTS  int64          `json:"client_ts"`  // Unix milliseconds
    Payload   map[string]any `json:"payload"`
    Dims      map[string]any `json:"dims"`
}
```

Wire format matches web SDK (snake_case):
```json
{
  "events": [{
    "session_id": "...",
    "event_id": "...",
    "event_name": "...",
    "client_ts": 1705315800000,
    "payload": {},
    "dims": {}
  }]
}
```

## Debug Mode

```go
client := eyesdk.NewClient(eyesdk.Options{
    Endpoint: "...",
    APIKey:   "...",
    TenantID: "t1",
    Debug:    true,
    Logger:   log.New(os.Stdout, "[eye] ", log.LstdFlags),
})
```

Output:
```
[eye] client created tenantId=t1 sessionId=
[eye] session established abc123
[eye] track name=purchase
[eye] flushing 1 events
[eye] flush complete
```

Validation errors returned instead of silently buffering.

## Cross-SDK Parity

| Feature | Web SDK | Go SDK |
|---------|---------|--------|
| Session persistence | localStorage | `SetSessionID()` |
| Ring buffer | ✓ | ✓ |
| Batch flush | ✓ | ✓ |
| Time-based flush | ✓ | ✓ |
| Identify/user_id | ✓ | ✓ |
| Device info | browser | server (os/arch; hostname opt-in) |
| Debug mode | ✓ | ✓ |
| Payload validation | ✓ | ✓ |

## Testing

```bash
cd sdk-go
go test -v
```

Tests cover:
- Ring buffer overflow behavior
- Batch flush triggering
- Session creation/reuse
- Identify merging
- Flush success/failure/requeue
- Parity with web-sdk (shared test vectors)

## Opt-in receipt-aware flush

Set `ReceiptAwareFlush: true` in Go client options when using an Eye API server that supports `POST /ingest/receipts`. The default remains the legacy flush behavior. Receipt-aware mode sends at most 100 events from one session per request; a complete accepted count finishes the chunk, while partial or ambiguous admission triggers one receipt lookup. Only positively confirmed IDs are removed, and unresolved events plus unattempted later chunks are requeued for the next manual or scheduled flush. A partial flush returns an error when unresolved events remain. Each chunk has a ten-second total deadline (or a shorter caller deadline). The default is one admission attempt. Set `ReceiptMaxAttempts: 3` (range 1–5, clamped; ignored outside receipt-aware mode) to enable bounded retries of unresolved events within that deadline. Transient transport failures, HTTP 408/429/500/502/503/504 and valid incomplete receipt results may be retried, with equal jitter on exponential delays starting at 50–100 ms. Valid Retry-After seconds or HTTP dates from admission or lookup extend the delay; a delay beyond the budget ends the current flush without an early retry. Permanent HTTP errors and malformed receipt identity responses stop the current flush. Caller cancellation interrupts requests and backoff. Unresolved events remain subject to the existing buffer limit; the budget is per chunk and per flush, not a lifetime delivery guarantee. Older servers or the separate collector may lack receipt lookup; ambiguous batches are retained and an error returned, not silently discarded. Buffer eviction still applies, and permanently rejected events may remain until evicted; no durable client-side storage or delivery guarantee is added. In both delivery modes, Track snapshots JSON payloads, dimensions and merged identity traits before enqueue; non-JSON values return an error without adding an event. Later caller or PeekBuffer mutations cannot change the original wire content. Callers must still avoid concurrent map mutation during Track. Diagnostic snapshot numbers use json.Number to avoid precision loss. Legacy non-receipt mode retains whole-batch acknowledgement, not mutable map references. Receipt membership is not proof of materialization or payload equality. See [core API](../api/core.md).

Receipt-aware flushes are serialized per client. An overlapping manual `Flush` returns `ErrReceiptFlushInProgress` without detaching events; threshold triggers coalesce while a flush is active, and subsequent timer/manual calls handle remaining events. A valid Retry-After on a transient admission or lookup response also defers later chunks and subsequent flushes on the same client, even when lookup is malformed or fails. A deferred `Flush` returns `*ReceiptRetryDeferredError` with `NotBefore`; it makes no admission request and retains pending events. The immediate receipt lookup for an ambiguous admission is still allowed to narrow confirmed IDs. The deadline is in memory only, not shared across clients or restarts.


### Credentialed HTTP redirects

The Go SDK does not follow HTTP redirects for session creation, ingestion or receipt lookups, including when a custom `http.Client` is supplied. Configure the final API base URL directly. This prevents sending tenant credentials or event data to a redirect destination and avoids turning an ingestion POST into a GET. A redirect is reported as a failure; buffered events remain subject to the configured queue limits. The SDK copies the supplied HTTP client without modifying its original redirect policy, transport or timeout.

Both `Options` and `DurableOptions` support these privacy controls for newly created sessions. They do not alter server-side IP/user-agent policy, manually supplied event data, or previously stored session metadata.
