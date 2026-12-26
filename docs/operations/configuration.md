# Configuration reference

Configuration struct keys and source defaults. All listed keys are explicitly bound to their uppercase environment variable names (for example, `ENABLE_POSTGRES_RLS`). Never commit secrets.

With `EYE_ENV=production` and a PostgreSQL driver, the server validates
`DATABASE_URL` and `INGEST_DATABASE_URL` at startup. Remote connections and
every fallback must use certificate and hostname verification. Configure
`sslmode=verify-full` and a trusted CA (for example with `sslrootcert`).
Unix sockets and loopback addresses are treated as local and may use a local
TLS-terminating proxy. This check does not verify the proxy's upstream
connection or deployed ingress TLS. Test those separately before rollout.
Migration-only mode does not enforce this runtime check. Existing remote
deployments using weaker modes must provision certificates before upgrading.

The bundled `docker-compose.postgres.yml` sets
`ALLOW_COMPOSE_POSTGRES_PLAINTEXT=true` for the exact hostname `postgres`.
This permits the existing unencrypted connection on the trusted Compose
network. It does not permit other remote hosts or fallbacks. Network traffic
to that service remains unencrypted. Configure PostgreSQL TLS and set
`ALLOW_COMPOSE_POSTGRES_PLAINTEXT=false` to require verification there too.
Standalone deployments keep the flag disabled by default.

| Key | Source default |
|---|---|
| `port` | `8080` |
| `db_path` | `"eye.db"` |
| `db_driver` | `"sqlite"` |
| `database_url` | — |
| `cors_origins` | — |
| `api_key_ttl_hours` | — |
| `broker_url` | — |
| `broker_stream` | `"eye-events"` |
| `broker_group` | `"eye-consumers"` |
| `broker_consumer` | `"eye-server"` |
| `enable_postgres_rls` | — |
| `admin_key` | `"dev-insecure-admin-key"` |
| `api_key_salt` | `"dev-insecure-salt"` |
| `retention_hours` | `24*30` |
| `snapshot_dir` | `"./snapshots"` |
| `pii_fields` | — |
| `pii_detection` | — |
| `schema_mode` | — |
| `dead_letter_notify_url` | — |
| `smtp_host` | — |
| `smtp_port` | — |
| `smtp_from` | — |
| `smtp_user` | — |
| `smtp_password` | — |
| `otlp_exporter_endpoint` | — |
| `geoip_database_path` | `""` |
| `model_registry_dir` | `"./models"` |

ADMIN_KEY, API_KEY_SALT and DATABASE_URL support the _FILE suffix.

An explicitly configured secret-file path that is unreadable or empty causes configuration loading to fail, rather than silently using an environment fallback or development default. Verify tenant isolation and the database role before enabling RLS.


Raw-event retention (`RETENTION_HOURS` and `PUT /settings`) is bounded to 2,562,047 whole hours to prevent duration overflow. A zero environment value retains the default 720 hours; a zero value in a settings update leaves the current value unchanged. Negative or oversized values are rejected. An invalid stored retention interval or a failed settings read pauses raw-event deletion until valid settings are available; it does not fall back to a potentially shorter window. Check retention-job warnings and correct the setting before relying on cleanup. Receipt retention remains independent.

### Optional session metadata suppression

| Environment variable | Helm `server` value | Default |
|---|---|---|
| `SESSION_DISABLE_IP` | `sessionDisableIP` | `false` |
| `SESSION_DISABLE_USER_AGENT` | `sessionDisableUserAgent` | `false` |
| `SESSION_DISABLE_DEVICE_INFO` | `sessionDisableDeviceInfo` | `false` |

Set these independently to `true` to suppress the respective session columns on creation and clear them on subsequent explicit session updates (including attempts to supply replacement values). Disabling IP also suppresses IP-derived location and skips startup GeoIP lookup/backfill. These flags are deployment-wide, apply to the API server, and must be consistent across replicas; Compose forwards them to the server. Legacy collection remains enabled by default for compatibility. User intelligence does not combine sessions lacking any explicit user identity, IP or user agent into one synthetic user.

These settings are not a historical purge or anonymization guarantee. Previously stored session rows not explicitly updated, intelligence snapshots, arbitrary event payload/dimensions, user IDs, free-form device metadata (unless separately disabled), upstream proxy/access logs, and backups are outside this control. Network infrastructure and request rate enforcement may still observe IP addresses. Review consent, automatic tracking, retention and deletion separately before deployment.


### Production authentication credentials

Production startup rejects blank credentials, development defaults and the checked-in sample credentials from `.env`, `.env.e2e` and `.env.example`. These files are development fixtures/templates, not production secret stores. Generate independent random credentials and inject them from your secret manager. Keep credential overrides and private keys untracked; ignore rules do not remove files already in Git history.

For Helm, create a same-namespace Secret with keys `ADMIN_KEY` and `API_KEY_SALT` using your external secret provisioning process, then set `server.existingAuthSecret` to its name. Do not combine that setting with inline `server.adminKey` or `server.apiKeySalt`. Both server and admin deployments reference the existing Secret (the admin receives only ADMIN_KEY). Combine with `server.existingDatabaseSecret` to avoid rendering credential material into a Helm-generated Secret. Existing inline configurations remain supported, but their values are stored in Helm release metadata. Secret changes require restarting affected pods; changing the API key salt invalidates existing hashed tenant credentials unless a compatible migration/reissue procedure is used. This does not implement automatic rotation or verify that historical Git objects and deployed secrets are clean.

### Receipt lookup observability

`eye_ingest_receipt_lookup_ids_total{outcome="confirmed|missing"}` counts event-ID membership checks after successful database lookups. Labels are limited to the two fixed outcomes; no tenant, session or event IDs are exported. Use `sum by (outcome) (rate(eye_ingest_receipt_lookup_ids_total[5m]))` for lookup volume. The same ID can be checked repeatedly; a confirmed receipt indicates admission, not necessarily materialization, and a missing receipt can reflect expiry. Neither outcome measures unique events, loss or SDK retry amplification. Invalid, rate-limited or failed lookups do not increment these counters; inspect existing `http_route_duration_seconds_count` for `route="/ingest/receipts"` and HTTP status to monitor request errors.

The bundled Grafana dashboard now includes receipt membership rate, receipt HTTP status rate, oldest active queued age and worker readiness/quarantine. Age is filtered for nonempty queues; absence alone is not proof of health. Inspect worker readiness and scrape availability separately, and do not sum sampled shared-queue counts across replicas.

HTTP request metrics and server span names use registered ServeMux patterns, not raw request paths. Unmatched or short-circuited requests are grouped under `unmatched`; HTTP redirects use `redirect`, and nonstandard methods use `OTHER`. The first final HTTP status is recorded. Live streaming route patterns are preserved through the shutdown-context wrapper. This limits new metric cardinality and avoids raw identifiers in span names; it does not purge previously exported metrics or traces.

`http_requests_total` and `http_errors_total` are now live Prometheus counters under their existing metric names, independent of database-statistics refresh. `/slo` uses a consistent process-local snapshot of requests and errors. For multi-instance and time-window reporting use Prometheus counter rates; this change does not establish a production SLO target.

The public/legacy-key session creation authentication path accepts at most 64 KiB of request body, including streamed requests. Requests without credentials are rejected before reading the body; oversized bodies return HTTP 413 before tenant verification or handler execution. The session audit middleware runs after successful authentication. Named administrator session creation follows the existing workspace authorization path. Verified tenant-key session creation is attributed to `tenant:<id>` rather than an administrator; raw credentials are not recorded.

`POST` and `DELETE /admin-sessions` reject repeated `x-admin-key` or `x-admin-session` headers with HTTP 401, consistent with administrator session authentication. Revocation uses the request context and returns a generic HTTP 500 on a database failure. A successful revocation remains idempotent (204 for an already revoked, unknown or absent token); it does not disclose whether the token existed. No credential values are returned by revocation.

Legacy administrator authentication rejects repeated `x-admin-key` (and repeated `x-admin-email` when resolving a role). Tenant/shared-key session creation rejects repeated `x-api-key`, `x-admin-key` or `x-admin-session`; legacy ingestion and receipt lookup reject repeated `x-api-key` or `x-admin-key`. These ambiguous requests return HTTP 401 before identity lookup or handler execution. Single-valued credentials retain existing precedence and authorization behavior. This concerns repeated HTTP header fields, not a change to the credential format.

### Administrator account request boundaries

The administrator account handler accepts one JSON object for `POST /admin-users` and `PUT /admin-users/{id}`, with a maximum body of 16 KiB including whitespace. Malformed JSON, null and trailing values return 400; larger bodies return 413. Existing account fields, invitation behavior and role authorization are unchanged. Account-handler responses are not cacheable (`Cache-Control: no-store`). Account reads and mutations use the request context, suppress SQL diagnostics for these operations and return generic database-failure messages instead of database details. This does not revoke existing credentials unless the existing account-change or deletion policy requires it.

When configured PII fields include either `user_id` or `userId` (case-insensitive, ignoring surrounding whitespace), newly created sessions omit their canonical user identifier. An explicit session update under this policy clears the previously stored identifier for that session. `[REDACTED]` is never a real canonical identity. This does not retroactively erase events, derived profiles, or backups; use the compliance workflow for data deletion.

HTTP `/ingest` and `/ingest/stream` preserve large integer literals in payload and dimensions (absolute value at least 2^53) in stored JSON rather than rounding them through binary64. Ordinary numbers, decimal/exponent spellings and envelope fields keep their previous normalization. This does not reconstruct previously rounded values or guarantee content-hash equality with a historical rounded event using a different ID. Analytics calculations, JavaScript JSON consumers and gRPC may still have numeric precision limits.

### Opt-in versioned schema admission

On the database-backed server, `SCHEMA_MODE=reject_versioned` requires exactly one registered schema for the authenticated tenant, event name and declared version on `/ingest` and `/ingest/stream`. Omitted versions default to 1; malformed versions and missing, duplicate or unreadable registrations are rejected. Validation uses the redacted payload and the existing minimal JSON Schema subset. Legacy `reject` mode and defaults are unchanged. Register every active version and upgrade all server replicas before enabling this mode; do not rely on it during a mixed-version rollout. It does not enforce automatic schema evolution compatibility or rewrite historical events. The standalone collector is not covered by this setting.

Opt-in `reject_versioned` accepts only the schema keywords `type`, `properties` and `required` at each level, with object, array, string, number, integer, boolean and null types. Fractional numbers do not satisfy integer constraints. Unsupported types or keywords are rejected instead of silently ignored. Duplicate schema keywords, duplicate property names (including escaped equivalents), and null or repeated required names are also rejected; review stored definitions before activating or upgrading strict mode. Review registered definitions before enabling this mode. Legacy `reject` validation remains unchanged; this is not full JSON Schema support.

Helm exposes `server.schemaMode` (default `off`) and `server.ingestReceiptRetentionHours` (default 720) as server environment settings, rejecting invalid values during rendering. Compose accepts `SCHEMA_MODE` from the environment, and the raw Kubernetes manifest explicitly defaults to `off`. Upgrade every server replica and register active schemas before enabling `reject_versioned`. Shorter receipt retention reduces the replay confirmation window; zero disables age-based receipt cleanup and can increase storage growth.

Tenant key rotation updates only credential fields in a single UPDATE, preserving concurrent quota or tier changes and never recreating a deleted tenant. Successful rotation invalidates the previous key and returns the new key once. Concurrent rotations follow database write order; operators should coordinate rotation requests. This does not cancel requests that authenticated before rotation.

The Grafana dashboard includes a five-minute, request-weighted fraction of HTTP responses without 429 or 5xx by ingestion/receipt route across replicas. No traffic yields no sample; traffic with no such errors yields 100%. Other 4xx responses remain in the denominator, and client-side transport failures are not observed. This is neither event delivery success nor an established production SLO. Separate panels show 429/5xx response rates and receipt cleanup deletion, error and saturated-cycle rates. Missing scrape data is not evidence of health.

For schema migration, register each active schema version and test representative nonsensitive payloads before enabling strict admission. Use `POST /schemas/{id}/validate?mode=reject_versioned` with `{"payload":{...}}` to preview the same redaction and payload constraints used by versioned admission without persisting events. It does not evaluate version resolution, tenant authorization, queue capacity, quotas or receipt uniqueness. Omitting the mode preserves legacy preview behavior. Validate activation in staging after upgrading all replicas; for rollback, disable strict mode first and retain historical schema versions. A successful preview is not a proof of compatibility for every payload.


### Optional schema compatibility preview

With an owner/admin credential, send the candidate schema definition as the raw JSON object in `POST /schemas/{id}/compatibility`, where `id` is the previous registered schema's ID. Each definition is limited to 64 KiB. For example, a candidate `{"properties":{"amount":{"type":"number"}}}` widens a previous integer constraint. The result is `{"compatible":true}` or `{"compatible":false,"reason":"type_narrowed","path":"/amount"}` (also `required_added` for newly required fields). The path identifies the first deterministic incompatibility using JSON Pointer escaping. Unsupported, ambiguous or non-object-root definitions are unassessable (HTTP 400); oversized request bodies return 413 and unknown IDs return 404.

The comparison is directional: every object accepted under the previous strict payload constraints must also satisfy the candidate. Unconstrained roots mean object payloads; other properties are open, so even adding a new optional *typed* property can narrow previously accepted payloads. Removing constraints or required names and widening integer to number are compatible. Compare every relevant previous version, not just the latest. This checks only the supported subset on already-redacted payloads; it does not compare changes in PII policy, version resolution, tenant ownership, quotas, receipt semantics or client behavior. It never writes registry rows or events, allocates a version, or automatically gates registration. Continue representative payload previews and staged mixed-version/rollback testing. Legacy defaults and standalone collector behavior are unchanged.


### Adaptive ingestion sampling thresholds

The API server uses the shared durable queue-depth observation to update both HTTP ingest handlers' acceptance rates. Set `INGEST_SAMPLING_LOW_DEPTH` (Helm `server.ingestSamplingLowDepth`, default 50) and `INGEST_SAMPLING_HIGH_DEPTH` (Helm `server.ingestSamplingHighDepth`, default 200). Compose forwards both values; the standalone Kubernetes manifest retains the same defaults. The allowed integer range is 1 <= low < high <= 2000. Startup rejects invalid values, and Helm validates the same bounds before rendering.

Below the low threshold, acceptance probability is 100%; at the low threshold through high minus one it is 50%; at or above high it is 10%. These rates, the default thresholds, and receipt/durability semantics are unchanged. The bounds are conservative configuration guardrails, not measured safe production queue sizes. Changes require a restart and must be coordinated across replicas. Use these options only after controlled staging comparisons of confirmed throughput, tail latency, backlog age, rejection reasons and resource use. This is not a hard queue cap or a cluster-wide rate limit, and it does not change the separate collector or guarantee delivery of sampled events.


### Pinned-version upgrade and rollback fixture

The Kubernetes Helm E2E workflow retains its same-image rollout and runs a separate mixed-version job against disposable kind and PostgreSQL/TimescaleDB resources. The previous server is built from commit `5aa408dc068f24a5ed514ef0e038471a63ebb3a7`; the current server is built from the tested checkout. The job verifies distinct image IDs, initializes the database with the previous server, and uses the current chart with two replicas, split runtime/ingest roles, external migration mode, RLS, materialized quotas, schema mode off and default sampling depths 50/200.

The job requires both server versions to appear simultaneously as ready Service endpoints during upgrade and Helm rollback to revision 1. It retains the existing DNS readiness, gRPC, PDB-aware eviction and SSE replay checks. Events admitted before upgrade and on the new version remain available after rollback; another event is admitted by the old version. Four events, receipts, session/quota totals, live sequence and an empty pending queue are reconciled, including duplicate admission rejection. The `KUBERNETES_VERSION_ROLLBACK` evidence marker is emitted only after these checks.

This fixture deliberately leaves the old compatible schema in place; it does not execute new migrations or prove rollback after destructive/incompatible DDL. It exercises only the pinned binary pair and compatible feature settings, not all release pairs or production service discovery. Upgrade every replica before activating features requiring newer semantics, and restore compatible configuration before rolling back. Validate the actual migration plan, backups, deployed image digests, credentials and recovery procedures separately in staging.
