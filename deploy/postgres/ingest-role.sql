BEGIN;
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

-- Authentication bootstrap: only return a tenant identity after matching
-- every requested session and a current credential. No table-wide bypass
-- grants or credential hash SELECT grants to the ingestion role.
CREATE OR REPLACE FUNCTION public.eye_verify_tenant_key(p_tenant text, p_hash text)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog
AS $func$
  SELECT EXISTS (
    SELECT 1 FROM public.tenants t
    WHERE t.id = p_tenant AND t.api_key = p_hash
      AND length(p_hash) = 64
      AND t.api_key_revoked_at IS NULL
      AND (t.api_key_expires_at IS NULL OR t.api_key_expires_at > statement_timestamp())
  );
$func$;

CREATE OR REPLACE FUNCTION public.eye_authenticate_ingest(p_sessions jsonb, p_hash text)
RETURNS text
LANGUAGE sql STABLE SECURITY DEFINER
SET search_path = pg_catalog
AS $func$
  WITH requested AS (
    SELECT DISTINCT value AS id FROM jsonb_array_elements_text(p_sessions)
  ), matched AS (
    SELECT s.tenant_id
    FROM requested r
    JOIN public.sessions s ON s.id = r.id
    JOIN public.tenants t ON t.id = s.tenant_id
    WHERE t.api_key = p_hash AND length(p_hash) = 64
      AND t.api_key_revoked_at IS NULL
      AND (t.api_key_expires_at IS NULL OR t.api_key_expires_at > statement_timestamp())
  )
  SELECT CASE WHEN count(*) = (SELECT count(*) FROM requested)
    AND count(*) > 0 AND count(DISTINCT tenant_id) = 1
    THEN min(tenant_id) ELSE NULL END FROM matched;
$func$;

REVOKE ALL ON FUNCTION public.eye_verify_tenant_key(text,text) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.eye_authenticate_ingest(jsonb,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.eye_verify_tenant_key(text,text) TO eye_ingest;
GRANT EXECUTE ON FUNCTION public.eye_authenticate_ingest(jsonb,text) TO eye_ingest;
DO $$
BEGIN
  IF to_regclass('public.eye_monthly_event_usage') IS NOT NULL THEN
    GRANT SELECT ON public.eye_monthly_event_usage TO eye_ingest;
  END IF;
END
$$;
COMMIT;
