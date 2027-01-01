# API Reference

Complete API documentation for the Eye Analytics Platform.

## Base URLs

- **REST API**: `http://localhost:8080`
- **gRPC API**: `localhost:50052`
- **Admin Panel**: `http://localhost:3000`

## Authentication

| Endpoint | Auth Type |
|----------|-----------|
| `/sessions` (POST) | Tenant API Key OR Admin Key |
| `/ingest`, `/ingest/stream` | Tenant API Key |
| `/query` | Admin Key |
| `/live-*` | Admin Key (via cookie) |
| `/tenants/*`, `/schemas/*`, `/cohorts/*`, etc. | Admin Key |

### Admin Key
Header: `x-admin-key: <admin_key>` (from `.env`)

### Tenant API Key
Header: `x-api-key: <tenant_api_key>`

---

## Sessions

### Create Session
```http
POST /sessions
Content-Type: application/json
x-api-key: <tenant_api_key>

{
  "tenant_id": "my-tenant",
  "device": {
    "screenWidth": 1920,
    "screenHeight": 1080,
    "platform": "MacIntel",
    "timezone": "America/Los_Angeles"
  }
}
```

**Response:**
```json
{
  "ID": "es1_...",
  "SessionID": "a1b2c3d4e5f6...",
  "TenantID": "my-tenant",
  "StartedAt": "2024-01-15T10:30:00Z",
  "LastSeen": "2024-01-15T10:30:00Z",
  "EventCount": 0,
  "UserAgent": "Mozilla/5.0...",
  "IP": "192.168.1.1",
  "DeviceInfo": "{\"screenWidth\":1920,...}"
}
```

### Update Session
```http
PUT /sessions?session_id=a1b2c3d4e5f6...
Content-Type: application/json
x-admin-key: <admin_key>

{
  "device": { "screenWidth": 2560 },
  "ip": "10.0.0.1",
  "user_agent": "Custom Agent"
}
```

### List Sessions (Admin)
```http
GET /sessions
x-admin-key: <admin_key>
```

---

## Event Ingestion

### Batch Ingest (Sync)
```http
POST /ingest
Content-Type: application/json
x-api-key: <tenant_api_key>

{
  "events": [
    {
      "session_id": "es1_...",
      "event_id": "evt-001",
      "event_name": "button_click",
      "client_ts": 1705315800000,
      "payload": { "button": "signup", "page": "/pricing" },
      "dims": { "plan": "pro", "source": "web" },
      "source": "client"
    }
  ]
}
```

**Response:**
```json
{ "accepted": 1, "rejected": 0 }
```

### Stream Ingest (Async)
```http
POST /ingest/stream
Content-Type: application/json
x-api-key: <tenant_api_key>

{ "events": [...] }
```

Returns immediately, processes asynchronously.

---

## Queries

### Query Events
```http
POST /query
Content-Type: application/json
x-admin-key: <admin_key>

{
  "tenant_id": "my-tenant",
  "session_id": "a1b2c3d4e5f6...",
  "event_name": "button_click",
  "from_ts": 1705276800000,
  "to_ts": 1705363200000,
  "dims_contains": "plan=pro",
  "sort": "desc",
  "page_size": 100
}
```

### gRPC QueryStream

The database-backed server requires `x-admin-key` or a valid `x-admin-session` gRPC metadata credential for both `QueryStream` and `LiveCounters`. Tenant ingestion keys do not authorize analytics reads. Missing, invalid, duplicated or revoked credentials return `UNAUTHENTICATED`. Admin sessions expire at their stored expiry and are revalidated before sending each response. Use TLS or a trusted private transport; never include admin credentials in browser SDKs. Health probes remain unauthenticated. Existing clients must attach an admin credential before upgrading.

```protobuf
rpc QueryStream (QueryStreamRequest) returns (stream QueryStreamResponse);

message QueryStreamRequest {
  string tenant_id = 1;
  string session_id = 2;
  string event_name = 3;
  int64 from_ts = 4;
  int64 to_ts = 5;
  string dims_contains = 6;
  int32 page_size = 7;
}

message QueryStreamResponse {
  repeated Event events = 1;
}
```

---

## Live Streams (SSE)

All require admin authentication via cookie.

### Live Counters
```http
GET /live-counters?tenant_id=my-tenant
Cookie: admin_key=<admin_key>
Accept: text/event-stream
```

**Stream:**
```
data: {"count": 1234}

data: {"count": 1235}

data: {"count": 1236}
```

### Live Session

Reads committed session state from the shared database, including events drained by another replica. On every connection the server sends the current snapshot, then polls approximately once per second and sends changed snapshots. Optional `tenant_id` restricts the session lookup; missing, erased, or out-of-scope sessions return a zero count and zero timestamp. The `X-Eye-Live-Mode: snapshot-v1` header identifies this contract. Reconnect to recover the latest state; intermediate updates may be coalesced, and individual event replay is not provided. A database failure returns 503 before streaming or disconnects an established stream. Clients must replace their local state with each snapshot.
```http
GET /live-session?session_id=a1b2c3d4e5f6...
Cookie: admin_key=<admin_key>
Accept: text/event-stream
```

**Stream:**
```
data: {"event_count": 5, "last_seen": "2024-01-15T10:30:00Z"}

data: {"event_count": 6, "last_seen": "2024-01-15T10:31:00Z"}
```

### Live Events
```http
GET /live-events?session_id=a1b2c3d4e5f6...
Cookie: admin_key=<admin_key>
Accept: text/event-stream
```

**Stream:**
```
data: {"events": [{"EventID": "evt-001", "EventName": "click", ...}]}

data: {"events": [{"EventID": "evt-002", "EventName": "scroll", ...}]}
```

### Committed counter snapshots (opt-in)

`GET /live-counters?tenant_id=my-tenant&mode=committed` uses the same admin authentication and response shape. Check `X-Eye-Live-Mode: committed-count-v1` before relying on the new semantics (old replicas may ignore the parameter). Each connection starts with the current number of retained raw events for that tenant; the server polls about every two seconds and sends changed counts. Queued but undrained events are excluded. Retention and erasure can reduce the count. Reconnect recovers current committed state, not intermediate notifications. Database errors return 503 before streaming or disconnect the stream; they never fabricate zero. Reads use the existing bounded query service, but large-tenant count cost still requires staging measurement. Omit `mode` for the legacy process-local admission counter.

## Persistent analytics buckets

Bucket counts are persisted during ingestion for fast historical charts. Existing events are backfilled when the server starts.

```http
GET /analytics/buckets?tenant_id=my-tenant&event_name=page_view&bucket=hour&from_ts=1705276800000&to_ts=1705363200000
Cookie: admin_key=<admin_key>
```

`bucket` accepts `minute`, `10minute`, or `hour`. The response contains bucket start timestamps and counts:

```json
[
  {"bucket": 1705276800000, "count": 42},
  {"bucket": 1705280400000, "count": 57}
]
```

---

## Admin Endpoints

### Tenants
```http
GET    /tenants                    # List all
POST   /tenants                    # Create { "Name": "acme", "APIKey": "key" }
GET    /tenants/:id                # Get one
DELETE /tenants/:id                # Delete
POST   /tenants/:id/rotate-key     # Rotate API key
PUT    /tenants/:id/tier           # Set tier { "tier": "growth" }
```

### Schemas
```http
GET    /schemas?tenant_id=xxx      # List schemas
POST   /schemas                    # Register { "tenant_id": "xxx", "name": "click", "definition": {...} }
```

### Cohorts
```http
GET    /cohorts?tenant_id=xxx      # List
POST   /cohorts                    # Create { "tenant_id": "xxx", "name": "buyers", "event_name": "purchase", "min_count": 3 }
POST   /cohorts/:id/materialize    # Materialize membership
GET    /cohorts/:id/members        # Get member session IDs
```

### Alerts
```http
GET    /alerts?tenant_id=xxx       # List
POST   /alerts                     # Create rule
POST   /alerts/:id/enable          # Enable
POST   /alerts/:id/disable         # Disable
DELETE /alerts/:id                 # Delete
```

### Settings
```http
GET    /settings                   # Get current
PUT    /settings                   # Update { "retention_hours": 168, "rate_limit_per_second": 200 }
```

### Dashboard Cache
```http
GET    /dashboard-cache            # Cached metrics (refreshed every minute)
GET    /dashboard-cache?tenant_id=xxx&from_ts=...&to_ts=...
GET    /dashboard-cache?tenant_id=xxx&from_ts=...&to_ts=...&summary=true
```

Time bounds use Unix milliseconds. The summary option returns counts without chart buckets for period comparisons. Online sessions and retention are workspace-wide cached values.

### Dashboard layouts

```http
GET    /admin/dashboard-layouts
PUT    /admin/dashboard-layouts
```

The GET response contains a revision and an array of dashboards. PUT replaces the shared configuration using the current revision. Owners and admins can write. A stale revision returns HTTP 409. Each dashboard has an `id`, `name`, and `widgets` array. Each widget has an `id`, `type`, `size`, and optional `title`. Supported sizes are `small`, `wide`, and `full`. The workspace supports up to 20 dashboards with up to 30 widgets each.

### Events Browser
```http
GET /events?tenant_id=xxx&event_name=click&from_ts=...&to_ts=...&sort=desc
```

### Replay
```http
POST /replay
{ "tenant_id": "xxx", "from_ts": 1705276800000, "to_ts": 1705363200000 }
```

---

## Event Schema

```json
{
  "event_id": "string (UUID)",
  "session_id": "string",
  "tenant_id": "string",
  "event_name": "string",
  "client_ts": 1705315800000,
  "ingest_ts": "2024-01-15T10:30:00Z",
  "payload": {},
  "dims": { "key": "value" },
  "source": "client|system",
  "is_aggregated": false,
  "aggregation_id": "",
  "experiment_id": "",
  "variant": ""
}
```

---

## Rate Limits

Tiers (requests/second):
- `free`: 50
- `starter`: 200
- `growth`: 1000
- `enterprise`: 5000

Default: 50. Configurable via `PUT /settings`.

---

## Error Responses

```json
{ "error": "description" }
```

| Status | Meaning |
|--------|---------|
| 400 | Bad request / validation error |
| 401 | Unauthorized (invalid/missing key) |
| 403 | Forbidden (admin endpoint with tenant key) |
| 404 | Not found |
| 429 | Rate limited |
| 500 | Internal error |
| 503 | Cache not ready (dashboard-cache) |

## Durable live event resume (opt-in)

`GET /live-events?mode=durable&tenant_id=my-tenant&session_id=my-session` uses committed per-session sequences, not client timestamps. Apply the database migration and upgrade all queue writers before opting in. The response acknowledges support with `X-Eye-Live-Mode: durable-events-v1`; clients must not interpret a legacy stream as durable.

Without a cursor the first message is an empty event array with the current checkpoint. Load historical data after receiving this checkpoint, then merge subsequent events by `EventID`. Resume using the SSE `Last-Event-ID` header (preferred) or the `after` query parameter; both carry the opaque checkpoint. Keep the same tenant, session and filters. A page contains up to 50 events in committed sequence order; filtered-out events still advance the checkpoint. Reconnecting to another replica uses the same database. Duplicate delivery is possible; this is not exactly-once delivery.

A missing retained sequence (retention, erasure, or unsequenced writes) causes a `reset-required` SSE event followed by disconnection, not silent advancement. Discard stale state, reload historical data and explicitly start a new tail without the checkpoint. A missing session returns 404 on a connection without a cursor; a resumed stream returns `reset-required` with reason `session_unavailable`. Old and embedded direct writers do not allocate durable sequences; the upgraded durable queue path does. Backup restoration and sequence reuse after database rollback are not covered by this resume contract. Legacy stream mode is unchanged.

The session dashboard acknowledges a checkpoint before fetching history with `GET /query?tenant_id=...&session_id=...&fresh=true`. Fresh reads bypass the query result cache, require both scopes, and limit pages to 500 rows. The dashboard retains at most 500 journey events, deduplicates replayed IDs, retries with the last validated checkpoint, and clears stale event rows on `reset-required`. Its rolling time window follows new events after the lower bound. This bounded display is not a full historical archive.

Checkpoint version 2 is advertised separately as `X-Eye-Live-Checkpoint-Version: 2`. The cursor is bound to the tenant, session, time filters and committed erasure revision. Changing filters requires a new tail; attempting to reuse a version-2 cursor with different filters returns 400. Version-1 cursors require an explicit reset on upgraded readers. A committed erasure conservatively invalidates all durable streams, including other tenants, so clients reload retained history and metadata even when already-delivered sequences were erased. On a confirmed missing session the dashboard discards session metadata, journey and table state and stops retrying. It accepts only the version-2 acknowledgement; older replicas must not be used as a fallback. Upgrade readers and writers before enabling the revised dashboard. The revision is polled, not an instantaneous revocation guarantee, and arbitrary database restoration without a changed revision remains outside this contract.

### gRPC committed counter snapshots

For the `LiveCounters` RPC, send `eye-live-counter-mode: committed` in addition to the admin credential and a nonempty `tenant_id`. Require initial response metadata `eye-live-counter-mode-ack: committed-count-v1` before accepting counts; an older replica may ignore the request metadata. The existing protobuf response remains `count`. The first message is a tenant-scoped retained raw-event count from the database, followed by changed snapshots approximately every two seconds. Reconnect recovers the current count, not individual intermediate notifications. Erasure and retention can decrease it; queued events are excluded. Database failures terminate with `UNAVAILABLE` rather than fabricated zero or legacy fallback. Without mode metadata, the process-local counter contract remains available, subject to admin authentication.

### Durable administrative replay contract

`POST /replay` accepts an optional `operation_id` (1–128 ASCII letters, digits, dots, underscores or hyphens). The production API admits retained original events via the scoped durable queue; `replayed` counts newly admitted events, `rejected` counts not-admitted events, and `operation_id` identifies the operation. Admission is not completed processing. Selection is bounded to 500 original events and 16 MiB of stored payload, dimensions and identifying fields; larger ranges fail with 422 before admission. Repeating the same tenant, exact time range and operation ID produces the same event identities, so duplicate admission is prevented while the receipt or raw event remains retained. New operation IDs deliberately create additional events. Omit the ID for a new operation each time, as with legacy calls. Already replayed rows are excluded as input. The admin page preserves the frozen operation in session storage before sending, so it can be retried after a reload without advancing a relative range. If browser storage is unavailable, recovery is limited to the open page. An unconfirmed operation ID blocks retry until an operator reviews the mixed-version deployment and explicitly discards the operation. Quiesce administrative replay during mixed-version upgrades, because old replicas do not implement operation identity or durable admission. This is not an exactly-once guarantee after erasure or retention expiry.

### PII redaction before persistence

`PII_FIELDS` (comma-separated JSON field names) and `PII_DETECTION` (key-name heuristic) apply recursively to event payloads, dimensions, and session device metadata on creation and update. Matching is case-insensitive and ignores surrounding whitespace. Matching values become `[REDACTED]` before durable admission, content hashing, quota accounting, aggregation, or persistence. A configured policy can change grouping and deduplication semantics; deploy consistently across writers. Configuring either `user_id` or `userId` redacts both JSON aliases and leaves the canonical event user identifier empty; stored redaction placeholders are never interpreted as an identity. This does not scan arbitrary string values, anonymize other top-level identifiers or event names, or retroactively remove previously stored values. Use the existing session metadata suppression controls and erasure APIs as appropriate. Redaction is not a guarantee of anonymization.

### Administrator invitations

Invitation acceptance is single-use and atomic across replicas. Changing the email, role or status of an invited administrator invalidates the previous token. An update that leaves the account invited issues a replacement when its identity or authorization changes, or the existing invitation has expired or is missing; the response includes `invitation_token` only when a new token is issued. Changing status away from invited clears the token. Treat invitation responses as sensitive and deliver replacements securely. Invitations do not bypass the configured identity provider or authorize tenant-scoped access.

## Client credentials

Tenant keys can be exposed in SDKs but are not admin credentials. Tenant-authenticated session creation returns an opaque capability in `ID` and a non-secret `SessionID` for administrative correlation. Use `ID` for event, receipt and player requests. For existing deployments, read the [client credential contract and staged rollout](core.md#publishable-client-credentials-and-rollout) before enabling strict mode.

## Event leaderboards

Select a tenant in the admin sidebar and open Leaderboards. Choose a fixed value or a numeric dimension from the last 250 samples per event. All matching rules apply. Preview before activating. Weeks start Monday in the selected timezone. Time windows use server ingestion time, with an exclusive end. Ties use ascending opaque player ID. A public board still requires the tenant API key. Non-public boards additionally require a player linked to a verified identity; anonymous players can access only public boards.

All routes require a single `tenant_id` query parameter. Use the existing admin credentials for management and `x-api-key` for player routes. Never ship admin credentials to clients. Send the player key in `Authorization: Bearer PLAYER_KEY`, never in dimensions or URLs.

1. Call `POST /players/resolve` with the opaque `ID` returned by session creation, e.g. `{"session_id":"es1_..."}` before tracking. Persist the returned player_key and send it again when resolving a new session. A session binds to one player. Events before binding are excluded. Use a fresh session after changing accounts. A lost guest key cannot be recovered from a session ID.
2. For Bazaar or another provider, the tenant backend must verify the login independently. It sends `{"Provider":"bazaar","Subject":"verified-id"}` to `POST /admin/leaderboards/ticket`. Exchange the single-use, two-minute identity_token alongside session_id at resolve or at `POST /players/link` with the guest bearer key. Save the returned key even after merging. Use GET or DELETE on `/players/me` to inspect the player or revoke this key.
3. Track normally. For prize boards enable Trusted and have the admin backend independently validate the saved event before POSTing `{"EventID":"evt"}` to `/admin/leaderboards/attest`. A client-supplied source cannot attest an event.
4. GET `/leaderboards/game/standings?tenant_id=t&limit=10` returns top and me even outside the first page. Unranked players have null rank. Use a board ID or slug. Other suffixes are around-me, periods and history. Pass period from periods to read a snapshot. Rank change compares the last distinct position. The worker starts a refresh cycle every 15 seconds. Flush acknowledges ingestion, not ranking completion.

Create a board with POST /admin/leaderboards, list with GET and edit with PUT using the returned ID and Version. POST the same config to /admin/leaderboards/preview for a dry run. POST /admin/leaderboards/rebuild with id to refresh the current period. The event contribution ledger survives routine event expiry. Changing rules or algorithm requires retained raw events for rescoring. Explicit session erasure removes its contributions.

```json
{"Slug":"game","Name":"Weekly","Period":"weekly","Timezone":"Asia/Tehran","Active":true,"Algorithm":"SUM","Rules":[{"Event":"status_updated","Fixed":10,"DailyCap":10},{"Event":"game_finished","Field":"score","Maximum":10000}]}
```

```ts
await eye.ensureSession(endpoint, apiKey);
await eye.ensurePlayer();
eye.track("status_updated");
await eye.flush();
const {top, me} = await eye.leaderboard("game");
```

The Go client exposes ResolvePlayer(ctx, key, ticket) and Leaderboard(ctx, id, key, limit). Use one client per player. Point clients to the API server. Run database migrations before upgrading an external-mode runtime.

For a mixed-version rollout, external mode can still serve analytics on the old schema when all ranking tables are absent. Ranking endpoints return 503 until migration, runtime grants and server restart. A partial schema fails startup validation.
