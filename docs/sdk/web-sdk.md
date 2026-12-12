# Web SDK Documentation

TypeScript client for browser-based event tracking with automatic batching, session persistence, and real-time features.

## Installation

```bash
cd web-sdk
npm install
```

## Quick Start

```typescript
import { EyeClient } from 'eye-sdk';

const eye = new EyeClient({
  tenantId: 'my-tenant',
  endpoint: 'https://api.example.com',
  apiKey: 'tenant-api-key',
  debug: true  // enables console logging
});

// Create/reuse session
await eye.ensureSession('https://api.example.com', 'tenant-api-key');

// Track events
eye.track('button_click', { button: 'signup' }, { plan: 'pro' });
eye.track('page_view', { url: '/pricing' });

// Identify user (adds user_id to all subsequent events)
eye.identify('user-123', { plan: 'pro', source: 'organic' });

// Manual flush
await eye.flush();

// Cleanup
eye.destroy();
```

## CDN Build

```bash
npm run build:cdn
# Outputs: dist/eye.min.js, dist/eye.min.js.map
```

```html
<script src="https://cdn.jsdelivr.net/gh/arashrasoulzadeh/eye@cdn/eye.min.js"></script>
<script>
  Eye.init({
    apiKey: '<tenant-api-key>',
    tenant: '<tenant-id>',
    endpoint: 'https://api.example.com'
  });
  
  Eye.track('button_click', { button: 'signup' });
  Eye.identify('user-123', { plan: 'pro' });
</script>
```

## EyeClient API

### Constructor

```typescript
new EyeClient(options: EyeClientOptions)
```

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `tenantId` | string | required | Tenant identifier |
| `endpoint` | string | undefined | API base URL (required for flush) |
| `apiKey` | string | undefined | Tenant API key (required for flush) |
| `storageKey` | string | 'eye_session_id' | Session cache namespace, scoped by tenant and endpoint |
| `persistSession` | boolean | true | Set false for memory-only session identifiers |
| `maxBufferSize` | number | 1000 | Ring buffer capacity |
| `batchSize` | number | 20 | Auto-flush when buffer reaches this |
| `flushIntervalMs` | number | 5000 | Auto-flush interval (0 = disabled) |
| `debug` | boolean | false | Enable core client lifecycle and validation diagnostics without raw identifiers or event content; CDN session and automatic tracking failures log fixed messages without raw exceptions or event names |

### Methods

#### `ensureSession(endpoint, apiKey, { forceNew }?)`
Creates or reuses a session via `POST /sessions`. Persists the session ID in localStorage unless `persistSession` is false.

```typescript
await eye.ensureSession('https://api.example.com', 'tenant-api-key');  // uses constructor endpoint/apiKey
await eye.ensureSession('https://api.example.com', 'key', { forceNew: true });
```

#### `getSessionId(): string | null`
Returns current session ID or null.

#### `track(name: string, props?: Record<string, any>, payload?: Record<string, any>)`
Queues an event. Auto-flushes if batch size reached.

```typescript
eye.track('purchase', { plan: 'pro' }, { amount: 99.99, currency: 'USD' });
```

- `name`: Event name (required)
- `props`: Dimensions (merged into `dims`, all values stringified)
- `payload`: Full payload object

#### `identify(userId: string, traits: Record<string, any>)`
Sets user identity. Merges `user_id` and traits into every subsequent event's `dims`.

```typescript
eye.identify('user-123', { email: 'user@example.com', plan: 'pro' });
```

#### `flush(endpointOverride?, apiKeyOverride?): Promise<void>`
Sends all buffered events to `/ingest`. Clears buffer on success.

#### `destroy()`
Stops the auto-flush timer and invalidates outstanding session creation. A late successful response from a superseded request rejects instead of assigning or persisting its identifier, including after CDN reinitialization. Existing established sessions and explicit later `ensureSession()` calls remain usable. This is not a network cancellation or server-side session erasure, and does not clear an already persisted identifier or cancel an in-flight flush.

#### `BufferLen(): number`
Returns current buffer length (for debugging).

#### `PeekBuffer(): Event[]`
Returns copy of buffered events (for debugging).

## Device Info Collection

Automatically collected (server can't derive these):
- `screenWidth`, `screenHeight`
- `viewportWidth`, `viewportHeight`
- `devicePixelRatio`
- `platform`, `language`, `languages`
- `timezone`

Sent with session creation, not with each event.

## Event Shape

```typescript
interface Event {
  eventId: string;      // UUID
  eventName: string;
  clientTs: number;     // Date.now()
  payload: Record<string, any>;
  dims?: Record<string, string>;
  sessionId: string;
}
```

Wire format (snake_case sent to server):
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

```typescript
const eye = new EyeClient({ 
  tenantId: 't1', 
  endpoint: '...', 
  apiKey: '...',
  debug: true 
});
```

Console output:
```
[eye] client created { tenantId: 't1', sessionId: 'abc' }
[eye] session established abc
[eye] track { name: 'click', props: { btn: 'buy' }, payload: { amount: 10 } }
[eye] flushing 1 events
[eye] flush complete
```

Validation errors throw instead of silently buffering.

## Testing

```bash
cd web-sdk
npm test  # vitest
```

Tests cover:
- Ring buffer behavior (overflow drops oldest)
- Batch flush triggering
- Session persistence (localStorage)
- Identify merging into dims
- Payload validation
- Wire format conversion

## TypeScript

Full type definitions included. Import types:

```typescript
import { EyeClient, EyeClientOptions, Event } from 'eye-sdk';
```

## CDN automatic tracking

All event categories below default to true except copyText and search. Set autoTrack to false to disable all tracking. Copied text and search queries can contain sensitive information; review privacy requirements before enabling them.

| Option | Purpose |
|---|---|
| `pageView` | Page views |
| `clicks` | Clicks |
| `pageExit` | Page exit |
| `formSubmit` | Form submission |
| `scrollDepth` | Scroll milestones |
| `rageClicks` | Repeated rapid clicks |
| `outboundLinks` | External links |
| `jsErrors` | JavaScript errors |
| `copyText` | Copied text |
| `video` | Video activity |
| `fileDownloads` | File downloads |
| `fieldChanges` | Ordinary field identifiers, not values; excludes password, hidden, email, telephone and file inputs, and explicit autocomplete purposes |
| `tabFocus` | Tab focus |
| `print` | Print |
| `deadClicks` | Non-interactive clicks |
| `search` | Opt-in search text (up to 200 characters); excludes explicit autocomplete purposes on the input or its associated form |
| `elementVisibility` | Tagged element visibility |
| `idle` | Inactivity |
| `connectivity` | Network connectivity |

```javascript
Eye.init({ tenant: 'my-tenant', apiKey: 'tenant-key', endpoint: 'https://api.example.com', autoTrack: { copyText: false, search: false }, idleTimeoutMs: 30000, forceNewSession: false });
```

Global methods: `init`, `newSession`, `identify`, `track`, `flush`, `getSessionId`, `destroy`.

## Opt-in receipt-aware flush

Set `receiptAwareFlush: true` in `new EyeClient({...})` or `Eye.init({...})` to use the API server's durable receipt endpoint. The default remains the legacy flush behavior. Each request includes at most 100 events from one session, with a ten-second total admission/lookup deadline per chunk. Full acceptance finishes the chunk; partial or ambiguous admission triggers at most one receipt lookup. Confirmed IDs are removed, while unresolved events and later unattempted chunks are requeued for the next manual or scheduled flush, subject to the existing oldest-first buffer eviction. Manual flush rejects when unresolved events remain or lookup fails; older servers may lack receipt lookup, in which case unresolved events are retained. Overlapping flushes using the same endpoint/key share the active operation; new arrivals wait for a later flush. Different endpoint/key overrides during an active receipt-aware flush are rejected. The opt-in mode snapshots JSON payloads when tracking, so non-serializable payloads throw and later caller mutations do not alter retries. By default there is one admission attempt per chunk. Set `receiptMaxAttempts: 3` (clamped to 1–5) to enable bounded retries of unresolved events within the same ten-second total chunk deadline. Transient transport failures, HTTP 408/429/500/502/503/504 and incomplete valid receipt results may retry, with exponential equal jitter beginning at 50–100 ms. Valid Retry-After seconds or HTTP dates from admission or lookup extend the delay; a delay beyond the budget ends the current flush. Permanent HTTP errors and malformed receipt responses stop the current flush. For cross-origin requests, the server must expose Retry-After through CORS for JavaScript to read it. Cancel a receipt-aware operation using `client.flush(undefined, undefined, controller.signal)` or `Eye.flush(controller.signal)`. An overlapping call with a different signal is rejected. Offline persistence, guaranteed page-exit delivery and materialization guarantees remain out of scope. See [core API](../api/core.md).

A valid Retry-After on a transient admission or receipt lookup response also defers later chunks and subsequent flushes on the same client, even if the lookup fails or is malformed. A deferred `flush()` rejects with `ReceiptRetryDeferredError` (its `notBefore` property is Unix milliseconds), without sending an admission request or detaching pending events. The immediate receipt lookup for ambiguous admission remains allowed. The advisory deadline is per in-memory client (including endpoint/key overrides) and does not survive page reload or coordinate other clients.

### HTTP redirect policy and legacy flush failures

All credentialed browser session, ingestion and receipt requests request Fetch's `redirect: "manual"` policy. Configure the final HTTPS API URL directly; redirect and opaque redirect responses fail without confirming events. Legacy in-memory flushes now requeue detached events on HTTP, network and JSON serialization failures, subject to their existing oldest-first buffer eviction policy. Successful legacy 2xx responses still do not prove individual durable admission; enable receipt-aware or durable mode for that guarantee. Custom Fetch implementations must honor redirect handling.

Automatically collected page, referrer, link, error-source and video URLs now retain only their HTTP(S) origin and path. Credentials, query strings, fragments and non-HTTP(S) URLs are excluded. Manual event content is unaffected. Paths, page titles, click text and error messages can still contain sensitive information; disable the relevant autoTrack categories where necessary. Previously collected data is not erased by this change. Set `autoTrack: { urlPath: false }` to retain HTTP(S) origins only in automatic page, referrer, link, error-source and video URL dimensions, and omit the separate page path. Existing defaults, automatic outbound/download classification and manual events are unchanged. Origins (including hostnames and ports), DOM metadata and explicitly enabled text can still contain identifying information; this is not anonymization. If starting from `resolveAutoTrack(false)` and selectively enabling event categories, explicitly set `urlPath: true` to restore path collection; the all-disabled profile also disables this option.

Browser session caching is always scoped to the tenant and exact collector endpoint. When the endpoint is omitted from the constructor, the first `ensureSession` binds it (and supplies the default API key if none was configured). Custom `storageKey` values are now scoped namespaces; old unscoped entries are neither reused nor deleted. Existing scoped default entries remain readable. Create a new client to change collector endpoints.

Automatic page views, clicks and JavaScript errors omit raw page titles, click text and error/rejection messages by default. To explicitly collect these dimensions, use `autoTrack: { pageTitle: true, clickText: true, errorMessage: true }` with the corresponding pageView, clicks and jsErrors categories enabled. Event names and counts are retained, but dashboards using title, text or message dimensions may change. URL paths, DOM IDs/classes and manually supplied identity traits can still contain sensitive information. Previously collected data is not erased.

Set `autoTrack: { domIdentifiers: false }` to omit DOM IDs, classes, field/form names and values of `data-eye-event` and `data-eye-view` from automatic click, rage/dead-click, form submission, field change and element visibility events. Event categories still fire, and tag/type dimensions are preserved where applicable. The default is `true` for compatibility; the all-disabled profile also disables identifiers, so explicitly set `domIdentifiers: true` if selectively re-enabling categories and wanting the previous metadata. This option does not change manual events, explicit identity traits, separately enabled text, URL collection, session device/IP controls or historical data. For stricter minimization combine it with `urlPath: false` and the default-disabled text options.

Set `autoTrack: { identity: false }` to stop the CDN automatic event handlers from attaching the explicit user ID and traits set by `Eye.identify()`. Manual `Eye.track()` calls still include those values; direct `EyeClient` behavior is unchanged. The default is `true` for compatibility, and the all-disabled auto-track profile sets it to `false`. This is not anonymization: session identifiers, URLs, other metadata, and previously collected events are unaffected.

For memory-only session identifiers, set `persistSession: false` in `new EyeClient(...)` or `Eye.init(...)`. The client reuses its in-memory ID until a forced new session or a new client instance, and does not read, write or remove localStorage entries. Default persistence remains enabled. This does not erase previously stored identifiers, disable automatic tracking, prevent server-side session creation or affect the explicit durable IndexedDB client. Configure those separately as needed.
