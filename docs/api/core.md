# Core API contracts

## Health

`GET /healthz` is unauthenticated and returns JSON `{"status":"ok"}` for process liveness. `GET /readyz` checks database connectivity with a two-second request deadline and requires a successful durable ingest queue drain within the previous 30 seconds. It returns HTTP 200 with `{"status":"ready"}` or HTTP 503 with `{"status":"not_ready"}`; dependency details are not exposed. Both endpoints reject other methods with 405. An empty queue counts as a successful drain.

## Sessions

POST /sessions uses tenant credentials and accepts required tenant_id plus optional user_id and device. Returns the session model with `ID`, an opaque client session capability (strict/dual mode), and `SessionID`, the non-secret stored identifier. Admin-authenticated GET with session_id returns details; otherwise returns a paginated list. Parameters: tenant_id, from_ts, to_ts, filter, limit, offset, sort, dir, include_user_tags. Time bounds are Unix milliseconds. PUT/PATCH with session_id accepts device, ip and user_agent to update metadata.

Session creation and metadata updates accept one JSON object with a maximum body size of 64 KiB, including trailing whitespace. Invalid JSON, null and trailing values on the session handler return HTTP 400; oversized bodies return 413. The tenant authentication path may reject malformed requests earlier with 401. Session handler responses carry `Cache-Control: no-store`; list count or read failures return a generic 500 rather than an apparently successful empty page. Admin credentials, metadata fields and pagination behavior are unchanged.

## Publishable client credentials and rollout

The tenant ID and `x-api-key` are publishable app credentials, not admin or verified-user credentials. Games and sites can call `POST /sessions`, `POST /ingest`, `POST /ingest/stream`, `POST /ingest/receipts`, `GET /leaderboards`, `GET /leaderboards/{id}/standings`, `GET /leaderboards/{id}/periods`, and `POST /players/resolve`. The ingestion and receipt routes additionally require the session capability issued to that client. Resolve the player using that same capability; player-specific operations use the returned player bearer key. Non-public boards require a player linked through a server-verified identity ticket, not merely an anonymous player key. Management, analytics, raw-event reads, erasure, identity-ticket issuance and attestation remain admin-only.

`POST /sessions` with a tenant key returns a versioned, random 256-bit capability in the existing `ID` field. Continue using this opaque value as `session_id` in event batches, receipt lookups, player resolve and link; the SDK signatures and wire field names are unchanged. The new `SessionID` response field is its non-secret storage identifier (SHA-256 of the UTF-8 capability, encoded as lowercase hex). Use the storage identifier for administrative queries, exports, compliance erasure and live streams. The server persists only this identifier, not the capability. Admin-authenticated session creation still returns a regular storage ID for admin-authenticated ingestion. Never log client capabilities or put them in URLs or analytics dimensions. Keep capabilities and player keys private to their own client, and use TLS. Possession of a stolen capability still enables that session's client operations.

Separate per-tenant, per-process token-bucket budgets apply to session creation, leaderboard/player requests and receipt lookups (free 5, pro 50, enterprise 500 requests/second; burst twice the rate). Existing event-tier limits, quotas and receipt global limits still apply. A throttled client receives 429 with `Retry-After: 1`. These are abuse limits, not cluster-wide guarantees; public keys cannot prevent a determined app user from fabricating their own events or exhausting their tenant's quota. For competitive scores, configure each applicable leaderboard rule as `Trusted` and attest only independently verified events through the admin-only endpoint; the client key cannot attest events.

**Deployment migration:** `CLIENT_SESSION_MODE=strict` is the default for fresh deployments. Strict mode rejects old raw session IDs from client routes (401 for ingest/receipts; 403 for player resolution). Previously issued IDs and queued events cannot be securely converted into capabilities; drain those queues and start fresh sessions before strict enforcement. For an existing installation with multiple replicas:

1. Deploy all API replicas with `CLIENT_SESSION_MODE=legacy`. New replicas accept both formats but still issue old IDs, so mixed old/new replicas remain compatible.
2. After every replica supports the capability, set `CLIENT_SESSION_MODE=dual`. New sessions receive capabilities; old 32-hex client IDs remain accepted temporarily. Rotate active sessions and drain old durable buffers across clients. Do not send new capability traffic to previous-version replicas.
3. Set `CLIENT_SESSION_MODE=strict` across all replicas once legacy queues are drained. New storage IDs are never accepted as legacy credentials, even in dual mode. Remove temporary compatibility settings. Do not downgrade to a binary that does not understand capabilities while clients have pending capability events.

Compatibility modes deliberately retain the legacy session-ownership weakness for existing 32-hex identifiers; they are migration-only, not a fully hardened configuration. Helm exposes `server.clientSessionMode` and Compose forwards `CLIENT_SESSION_MODE`.

## Ingestion

POST /ingest or /ingest/stream uses tenant credentials, the client session capability in every `session_id`, and an events array. Response contains accepted and rejected counts; rejected includes sampled-out events. HTTP 429 indicates rate limiting.

On the API server, append `?sampling_details=1` to either ingestion route to request two additional response fields: `sampled` (number of attempts dropped by adaptive sampling) and `sampled_indices` (zero-based positions in the original `events` array, in ascending order; empty array if none). `sampled` is already included in `rejected`; do not add it again. For example, `{"accepted":1,"rejected":2,"sampled":1,"sampled_indices":[1]}` means one of three attempts was sampled out before service admission, and another was rejected by the service. This does not identify which unsampled event was rejected, distinguish duplicates from other service rejections, or establish that a sampled-out event ID was never admitted on an earlier attempt. It is not a receipt lookup or a guarantee of persistence. Older servers and the separate collector may omit these optional fields; clients must treat absence as unknown rather than zero. HTTP errors retain their existing contract.

## Query

GET /query uses admin authentication. Parameters: tenant_id, session_id, event_name, dims_contains, sort, from_ts, to_ts, limit, offset and cursor. Default limit is 100. page=true returns items, total, limit and offset; otherwise an array, with X-Next-Cursor when available. Both `fresh` and `page` are optional single-valued flags accepting only `true` or `false`. Invalid or repeated values return HTTP 400. All query handler responses use `Cache-Control: no-store`; this does not disable the server-side result cache unless fresh history or text search is requested.

## SQL

GET /query-explorer?tenant_id=... discovers property keys. POST uses admin-user authentication and the body below. Returns columns, rows, truncated and duration_ms. Body limit is 32768 bytes; unknown fields are rejected.

Both SQL and dimension-analysis POST requests accept exactly one non-null JSON object, including trailing whitespace, within the existing 32 KiB body limit. Unknown fields, malformed JSON and trailing values return 400; oversized bodies return 413. Malformed query strings and repeated `tenant_id` or `mode` parameters return 400. All explorer-handler responses carry `Cache-Control: no-store`; query failures return a generic message rather than raw database diagnostics. Existing authentication, supported query expressions and mode selection are unchanged.

```json
{"tenant_id":"example","sql":"SELECT COUNT(*) FROM events","from_ts":0,"to_ts":0}
```

## gRPC query checkpoints

`eye.v1.Collector/QueryStream` returns events in ascending `(client_ts, event_id)` order. To continue after an interruption, persist the timestamp and event ID of the last successfully processed event, and reissue the same tenant-scoped query and filters with the following outgoing gRPC metadata:

| Key | Value |
|---|---|
| `eye-query-after-client-ts` | Signed decimal Unix milliseconds (including zero). |
| `eye-query-after-event-id-bin` | Original event ID bytes; use the gRPC client's binary metadata support. |

Both keys must occur exactly once, with a nonempty ID of at most 4096 bytes and a nonempty tenant filter. The resumed query starts strictly after the checkpoint, including when several events share a timestamp or the checkpoint row has been deleted. Before processing any resumed responses, require initial response metadata `eye-query-resume: v1`; an older server may ignore the request metadata and return the entire query. Treat absent acknowledgement as unsupported, not a successful resume.

This is client-managed continuation, not automatic retry or a database snapshot. Events inserted at or before the checkpoint may require a new full query. Persist checkpoints only after downstream processing succeeds; use idempotent downstream processing if checkpoint persistence and processing cannot commit atomically.

## Durable ingestion receipt lookup

The API server supports `POST /ingest/receipts` with `x-api-key` and a JSON body such as `{"events":[{"session_id":"s1","event_id":"e1"},{"session_id":"s1","event_id":"e2"}]}`. Supply 1–100 distinct event IDs belonging to one session, each ID at most 1024 bytes, with a body of at most 64 KiB. Only receipts for the authenticated tenant and supplied session are returned, in request order: `{"admitted_event_ids":["e1"]}`. A successful empty list means no matching receipt was visible at lookup time. A receipt indicates durable queue admission, not completed materialization, payload equality or permanent retention. Absence does not prove that the event was never admitted: receipts may expire, be erased, or be created concurrently. Retry only with original event IDs and content, using bounded backoff; never treat an HTTP error as an empty list. The endpoint returns 401 on failed authentication, 400 on invalid input, 413 for an oversized body, 429 on lookup throttling and 503 on database failure. It is not available on the separate collector, and admin-key-only access is deliberately not supported. The publishable tenant key is not a user-level credential: receipt lookups also require possession of the session capability. A stored administrative session identifier is insufficient in strict mode. No event payload, content hash or timestamp is returned.

### HTTP request throttling and retry hints

When the API server's request limiter rejects `/ingest`, `/ingest/stream` or `/ingest/receipts` with HTTP 429, it also sends `Retry-After: 1` as an advisory minimum delay in seconds. This does not reserve tokens or guarantee admission on the next attempt. Per-event sampling and quota rejections can still appear in a successful HTTP response; the header does not classify those rejections. Allowed cross-origin browser clients can read the header through CORS. Other error/status contracts remain unchanged.

## Erasure scope

Tenant analytics erasure also removes attributable cohort memberships, experiment assignments and global inference snapshots, while retaining cohort/experiment definitions. Session erasure deletes attributable event and session inference snapshots and invalidates the affected global user inference for recomputation from surviving sessions. PostgreSQL erasure coordinates with global scoring and removes matching dirty-session markers and invalidates the tenant scoring checkpoint. These are transactional database changes, not complete user/account erasure. Historical session aggregates without provenance, legacy profiles and labels, orphaned event inferences whose source identity has expired, model artifacts, logs and backups require separate assessment. Experiment assignment writes coordinate with erasure and reject sessions that do not exist in the experiment's tenant. Deleting an experiment removes its assignments.

`GET /query` accepts page sizes from 1 to 1000 (default 100; fresh history still requires at most 500). Invalid limit, offset, time bounds, inverted ranges and repeated filter parameters return HTTP 400 before querying. gRPC QueryStream accepts page size 0 for the default and rejects negative values or values above 1000 with INVALID_ARGUMENT. These are row limits, not response-byte limits or query-cost guarantees.

## Session journeys

`GET /analytics/journeys?tenant_id=t1&from_ts=0&to_ts=1000&step=view&step=cart` requires administrator authentication and a nonempty tenant. Supply inclusive Unix millisecond bounds spanning at most 31 days; omit repeated `step` parameters to explore the root. The optional prefix has at most seven event names. The response includes `sessions`, `ended`, `other` and `branches` (event name and session count). Paths contain consecutive nonaggregated events observed within the window, ordered by client timestamp then event ID. The 20 largest branches are shown, with remaining sessions counted in `other`. An observed ending is not necessarily abandonment. HTTP 400 rejects invalid scope; HTTP 422 rejects windows with more than 20,000 matching events, without returning partial counts. Query failures return 503. The admin journey page uses the global tenant and time-range selectors. No user-level cross-session stitching is performed.


### Event text search

`GET /query` accepts an optional `search` parameter to match a literal substring in event names, stored payload JSON or dimensions JSON. Provide one nonempty tenant and inclusive Unix millisecond bounds spanning at most 31 days; the nonblank term is limited to 256 UTF-8 bytes. Wildcards are literal and matching uses database lowercase semantics (Unicode case folding varies by database). Other filters remain conjunctive. Results and totals use the same search predicate; search bypasses result caching and uses the existing read budget. Invalid search scope returns 400 and query failure returns 503. This is bounded substring search, not an indexed full-text ranking engine. Avoid entering sensitive values: request URLs may be recorded by infrastructure logs.


## Bounded complete export

The existing admin-authenticated `GET /export/events` accepts an opt-in `complete=true` mode for scheduled jobs. Supply exactly one nonempty `tenant_id`, inclusive Unix millisecond `from_ts` and `to_ts` (at most 31 days), `limit` (1–1000), and optionally an exact `event_name` or `session_id`. JSON is the only supported complete-mode wire format. A fresh query returns all rows in the bounded observed snapshot with `X-Eye-Export-Complete: true`, or 422 if the requested limit would truncate it; invalid or ambiguous filters return 400, read failures 503. It does not guarantee late-arriving events are already present. This complete-mode contract is opt-in; manual exports do not include the completeness guarantee.

Manual `format=csv` exports prefix formula-like text cells (including leading tab, carriage return or newline) with an apostrophe to reduce spreadsheet formula execution risk. This intentionally changes those CSV cells; use JSON when exact original text is required.
