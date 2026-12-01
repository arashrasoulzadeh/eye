-- Provision inside a dedicated Eye database as the database owner/admin.
-- Set the eye_runtime login password separately via your secret manager.
-- This is a DML-only shared service role, NOT a tenant-scoped role.
-- BYPASSRLS is deliberate: the current server's cross-tenant admin and
-- maintenance jobs still use the same connection. Never issue to tenants.
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'eye_runtime') THEN
    CREATE ROLE eye_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS;
  END IF;
END
$$;

ALTER ROLE eye_runtime NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS;
-- PUBLIC CREATE would let a non-owner runtime create objects. This is
-- intended for a dedicated Eye database, not a shared application schema.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM eye_runtime;
GRANT USAGE ON SCHEMA public TO eye_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO eye_runtime;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO eye_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO eye_runtime;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO eye_runtime;
-- Run default-privilege statements as the actual object-creating role.
-- Do not grant the runtime membership in the migration/owner role.

-- Preserve the optional trigger-maintained ledger's read-only grants on re-provisioning.
DO $$
BEGIN
  IF to_regclass('public.eye_monthly_event_usage') IS NOT NULL THEN
    REVOKE ALL ON public.eye_monthly_event_usage FROM eye_runtime;
    GRANT SELECT ON public.eye_monthly_event_usage TO eye_runtime;
  END IF;
END
$$;
