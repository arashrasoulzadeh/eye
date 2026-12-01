-- Run after migration-only mode as the actual schema owner in a dedicated Eye database.
-- Set login password via secret manager; do not grant any owner/runtime role membership.
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'eye_ingest') THEN
    CREATE ROLE eye_ingest LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
  END IF;
END
$$;
ALTER ROLE eye_ingest NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE ALL ON SCHEMA public FROM eye_ingest;
GRANT USAGE ON SCHEMA public TO eye_ingest;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM eye_ingest;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM eye_ingest;
GRANT SELECT, INSERT, UPDATE, DELETE ON pending_stream_events TO eye_ingest;
GRANT SELECT, INSERT ON ingest_receipts, events TO eye_ingest;
GRANT SELECT ON sessions TO eye_ingest;
GRANT UPDATE (event_count, last_seen) ON sessions TO eye_ingest;
GRANT SELECT, INSERT, UPDATE ON aggregate_counts, event_buckets TO eye_ingest;
-- No broad default grants. Repeat after any schema changes that require new permissions.
-- Tenant-scoped preflight reads; credential hashes are not needed.
GRANT SELECT (id, tier, monthly_event_limit, monthly_storage_limit) ON tenants TO eye_ingest;
GRANT SELECT ON schemas, experiments, experiment_assignments TO eye_ingest;
