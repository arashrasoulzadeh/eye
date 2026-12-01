# Production deployment

Use the [production runbook](https://github.com/arashrasoulzadeh/eye/blob/main/deploy/PRODUCTION.md) as the operational source of truth.

Copy .env.example to .env, replace placeholders and keep secrets outside Git. Configure ADMIN_KEY, API_KEY_SALT, DATABASE_URL and exact CORS_ORIGINS. Production mode rejects development credentials.

```sh
./deploy/deploy.sh
```

The script pulls prebuilt GHCR images. Pin image tags for reproducible deployments. PostgreSQL requires DB_DRIVER=postgres. Redis Streams can be enabled with docker-compose.redis.yml. Kubernetes manifests, Helm and Terraform are in deploy/.

## Migration and recovery

Stop ingestion before migrating SQLite. Back up first and retain the original volume.

```sh
CONFIRM_MIGRATION=YES ./deploy/migrate.sh
```

Run deploy/backup/postgres-backup.sh daily and restore-drill.sh monthly against an isolated target. Store backups and checksums independently.

## Security and verification

Use a non-owner database role. Enable PostgreSQL RLS only after tenant-context integration tests pass. Verify health, authenticated session creation, ingestion and metrics after deployment. Configure Prometheus rules and Alertmanager receivers.

Use `/healthz` for process liveness and `/readyz` for database and durable ingestion-worker readiness. Readiness returns HTTP 503 if the database cannot respond within two seconds or if the worker has failed its last drain or has not successfully drained within 30 seconds. Each worker drain is limited to 10 seconds. An idle queue is healthy; backlog size and end-to-end ingestion latency must be monitored separately. The API server currently uses the database-backed queue for both ingestion routes, not the optional Redis stream implementation.

Each drain cycle processes up to ten percent of the backlog (rounded up), capped at 500 events in batches of at most 50. After two seconds, the worker yields before starting another batch; the hard cycle timeout remains ten seconds. These limits are not throughput guarantees. Measure backlog age and capacity in production.

At `/metrics/prometheus`, `eye_ingest_oldest_pending_timestamp_seconds` records the oldest active pending row (zero when empty), `eye_ingest_last_successful_drain_timestamp_seconds` records the worker heartbeat, `eye_ingest_worker_ready` indicates readiness, and `eye_ingest_quarantined_rows` counts invalid pending rows. Backlog age is current time minus the nonzero oldest timestamp. Alerts trigger after two minutes of worker failure, five minutes with backlog age above 300 seconds, or five minutes with quarantined rows. These thresholds are starting points; tune them to actual load. The partial queue index is created during migration and may take time on a large existing database.

Within each tenant group of a drain batch, aggregate keys and session counter increments are coalesced. Live session snapshots and individual event notifications are emitted only after commit; subscribers receive the final session count for each group rather than intermediate counts. CI exercises PostgreSQL with a non-owner RLS role and measures SQLite drain performance. Production throughput and memory usage still require separate load tests.

Queue admission inserts at most 50 events per SQL statement in one request transaction. Conflict-aware RETURNING reports only rows actually inserted, including concurrent retries while events remain pending. A failed statement rolls back the entire request. PostgreSQL CI exercises concurrent producers and two independent drain workers; SQLite CI measures enqueue and drain allocations and duration. This does not establish exactly-once delivery across queue removal and later retries or production load capacity.

The `ingest_receipts` table retains event ID, content hash (except intentional replay), and acceptance timestamp, but not payload. Receipt and pending row commit atomically; retries remain rejected after dequeue. Stop older writers before upgrade: startup migration seeds receipts for existing pending rows, not all historical persisted events. Receipts expire after 30 days (720 hours) by default. Configure `INGEST_RECEIPT_RETENTION_HOURS` between 0 and 87600 hours; zero disables automatic cleanup. Receipts linked to any pending row, including quarantined rows, are preserved. Cleanup runs every ten seconds, at most ten batches of 1,000 rows within a five-second deadline. After expiration, duplicate protection falls back to existing event checks. This policy is independent of event retention; assess storage, cleanup capacity, and deletion/privacy requirements. Protection covers the durable queue path, not other direct event writers.

PostgreSQL CI runs a paced load scenario with four producers, 20 rounds and 4,000 events (target 200 events/second), using the actual worker loop. It records batch admission p95, sampled peak queue depth and final drain time, and verifies durable counts. A separate test times deletion of 10,000 expired receipts. Run these tests only on a disposable integration database with `EYE_RUN_INGEST_LOAD=1`. The `eye_ingest_receipt_cleanup_deleted_total`, `eye_ingest_receipt_cleanup_errors_total` and `eye_ingest_receipt_cleanup_saturated_total` counters report deletion volume, failures and cycles reaching the row budget. The theoretical cleanup ceiling is 1,000 rows/second per instance, not guaranteed capacity; alert thresholds are provisional.

`INGEST_DRAIN_MIN_EVENTS` sets an optional minimum drain target per cycle (0–500, default 0 preserves the ten-percent policy). The target is the larger of that setting and ten percent rounded up, capped by queue depth and 500. The two-second soft budget and ten-second hard deadline still apply, so this is not a guaranteed minimum processed count. PostgreSQL CI compares the same paced workload with floors 0 and 250. PostgreSQL receipt cleanup materializes candidate IDs and skips locked receipts; SQLite retains the portable deletion path.

For the existing RLS-managed tables, migration restores the managed tenant policies and re-enables RLS in one transaction. An additional restrictive policy prevents unrelated permissive policies from widening the tenant boundary. Table owners and BYPASSRLS roles still bypass RLS. Run migrations with an authorized DDL role; policy replacement takes table locks and should be coordinated with deployment. Do not customize the managed policies in place. This hardening does not establish complete RLS coverage for all tables or request paths.

Both `/ingest` and `/ingest/stream` carry the authenticated tenant identity from middleware to the service, which rechecks session ownership before admission. The trusted administrator-key path retains multi-tenant ingestion compatibility. Request bodies are limited to 4 MiB; oversized requests return HTTP 413. This is not a substitute for complete database-role separation or an audit of every API path.

Tenant analytics deletion at `/tenants/data/{tenant_id}?confirm=true` now atomically removes raw events, sessions, schemas, questions, aggregate counts, live/compacted buckets and attributable pending rows and receipts. New receipts retain tenant ID. PostgreSQL erasure takes an exclusive advisory transaction lock against shared queue admission/drain locks; SQLite uses its transactional writer semantics. Both HTTP ingestion services recheck session existence and ownership in the admission transaction. Deletion can temporarily block queue processing for all tenants; use a maintenance window for large tenants. Legacy receipts without attributable ownership and malformed unattributed quarantined rows cannot be reliably erased by tenant. Other derived stores, caches, backups, direct writers and session-level erasure are outside this guarantee; this is not complete account erasure or compliance certification.

Session erasure at `/compliance/erase` uses the same queue coordination lock and atomically removes the session, raw events, attributable pending rows and receipts, cohort memberships and experiment assignments. New receipts retain the session ID for erasure. Historical aggregates and time buckets are not reconstructed because exact session contribution provenance is unavailable. Unattributable legacy receipts, process-local live snapshots, other derived stores and backups remain outside this guarantee; this is not complete user erasure or compliance certification.

After successful session or tenant erasure, the server evicts matching process-local live snapshots and buffered notifications, closing affected subscriber streams. Local post-commit publication is coordinated with erasure; failed erasure leaves the cache unchanged. Immediate coordination is process-local. Each committed erasure updates a shared, payload-free singleton revision token in the same transaction. Each replica polls the primary database every second; a changed token or failed read clears its entire local live cache and closes local subscriber streams. Unrelated sessions can therefore temporarily lose live snapshots. Actual convergence depends on scheduling, local publication locks and database availability; one second is a polling interval, not a latency guarantee. Already transmitted messages cannot be recalled. Upgrade all replicas together; older writers do not update this token. Subscriptions with no cached tenant identity carry no tenant data to evict.

### Separate PostgreSQL migration and runtime credentials

`DB_MIGRATION_MODE=startup` (default) preserves legacy automatic migration. To separate privileges, run the server binary as a one-off migration job with `DB_MIGRATION_MODE=only`, the owner/migration `DATABASE_URL`, and your intended `ENABLE_POSTGRES_RLS` value. It exits after DDL, before starting HTTP/gRPC listeners or background jobs. Provision `eye_runtime` using `deploy/postgres/runtime-role.sql` in a dedicated Eye database; set its password through your secret manager, and run default-privilege statements as the actual object-creating role. Then run the server with `DB_MIGRATION_MODE=external`, the runtime `DATABASE_URL` and the same RLS setting. External mode checks role privileges, model columns and table DML grants, and refuses owner/DDL-capable credentials. The shared runtime role deliberately has BYPASSRLS because current cross-tenant administrative and maintenance paths share one connection. This separates DDL from DML, not tenant access; never provide runtime credentials to tenants. The separate `eye_app` role remains non-bypass for scoped integration tests. Before each upgrade, run the migration-only job again, then deploy runtime replicas. Do not mount owner credentials in runtime pods. Compose exposes `DB_MIGRATION_MODE` and accepts a runtime `DATABASE_URL` override in the PostgreSQL overlay. Kubernetes and Helm expose the mode; provision the one-off migration job separately. External mode is PostgreSQL-only; SQLite keeps automatic migration.
