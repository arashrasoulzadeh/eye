# PostgreSQL warehouse exports

The optional Linux operator-run `deploy/warehouse_export.py` job fetches the complete event export for one tenant and one completed UTC day, and delivers it directly to a separate PostgreSQL analytics database. It reuses the bounded complete-export API and source retry logic. No scheduling service is installed automatically; use a service-manager timer or cron.

## Setup

Provision a separate database as its owner, using `deploy/warehouse/postgres.sql`. Do not point the exporter at Eye's operational database. Provision a non-owner loader login with CONNECT and TEMP on the destination database, USAGE on `eye_warehouse` and SELECT, INSERT, UPDATE, DELETE on `eye_warehouse.events`. Use a dedicated destination per security boundary or enforce additional warehouse-side row policies; table-level grants alone do not isolate warehouse tenants.

Supply the workspace-wide Eye admin key through a protected `EYE_EXPORT_ADMIN_KEY` environment setting. Supply the absolute path of an owner-only (0600) libpq password file in `EYE_WAREHOUSE_PGPASSFILE`, and the trusted CA certificate path in `EYE_WAREHOUSE_SSLROOTCERT` (or configure libpq's default root certificate). Install Python 3 and a trusted PostgreSQL client (`psql`). No password or raw event data is passed as a command argument. The child process does not inherit source credentials or ambient libpq overrides.

```bash
python3 deploy/warehouse_export.py --endpoint https://eye.example --tenant example --host warehouse.example --database analytics --user loader --retention-days 30
```

TLS hostname verification is required by default; `--allow-insecure-loopback` permits cleartext only for literal loopback addresses in development. Schedule after the previous day ends and ingestion queues drain. Optionally select `--day YYYY-MM-DD` within the retention window. Each job is limited to 1–1,000 rows and approximately 16 MiB of source data; a larger day fails, rather than silently truncating. This initial connector does not split large days into partitions.

## Delivery and retention

Each batch is one transaction. The stable identity is SHA-256 of the configured source endpoint (without trailing slash), tenant ID and event ID. The destination stores source ID, tenant ID, event ID, event name, client timestamp, and the complete row as JSONB. Retry of the same batch upserts the same keys; up to three attempts are made on destination failure, with time limits and no raw database diagnostics in job output. Concurrent writes for the same source and tenant use a transaction-scoped lock. The transaction also prunes that source and tenant's rows older than the configured UTC retention cutoff. A failed transaction does not partially publish or prune. A final transport error can still mean an unconfirmed commit; rerun the same job.

Keep the endpoint spelling and retention policy stable for each source and tenant. Destination retention runs only when a job succeeds; configure separate cleanup and monitoring for disabled jobs. Existing rows missing from a subsequent source snapshot are not deleted automatically. Late arrivals need backfill; source erasure requires independent deletion of destination rows and backups. Never use an old export to recreate erased data. Secure raw identifiers and payloads, and apply your warehouse's access controls. This connector does not provide exactly-once transport, a production recovery guarantee, or built-in admin scheduling.

## Explicit tenant erasure in the warehouse

For an approved **whole-tenant** erasure, first stop and drain every export/backfill job for that source and tenant, erase the source data as appropriate, and verify the exact destination database, original source endpoint spelling and tenant ID. The separate purge mode irreversibly removes every row in that source/tenant scope, including rows outside the current retention window. It is not a single-user or date-range erasure tool.

```bash
python3 deploy/warehouse_export.py --endpoint https://eye.example --tenant example \
  --host warehouse.example --database analytics --user loader \
  --purge-tenant --confirm-endpoint https://eye.example --confirm-tenant example
```

Both confirmation values must match exactly; date, retention and row-limit flags are rejected in purge mode. Only the destination credential is needed; the Eye source API is not contacted. The operation uses the same source hash and advisory lock as delivery, deletes only the selected source and tenant, and checks for remaining rows before commit. PostgreSQL's `row_security=off` makes queries fail if RLS would restrict them; it does not bypass policies or grant privileges. Use a properly authorized destination operator and independently verify the result. If the bounded transaction cannot be confirmed, keep jobs stopped and investigate before retrying the same scope. A repeated successful purge is idempotent while writers remain stopped.

This operation does not delete source records, local exports, other endpoint aliases, replicas outside normal replication, logs or backups. It does not install a tombstone: a restarted or in-flight export can recreate data. Do not resume a job for an erased tenant; reconcile all copies under the applicable erasure policy. Production erasure requires independent verification and operator approval.
