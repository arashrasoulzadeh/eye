-- Opt-in materialized quota usage for a dedicated Eye PostgreSQL/Timescale database.
-- Run as the table owner, after migrations and role provisioning, with all
-- writers stopped. Re-run to rebuild after restores or out-of-band maintenance.
BEGIN;
LOCK TABLE public.events IN SHARE ROW EXCLUSIVE MODE;

CREATE TABLE IF NOT EXISTS public.eye_monthly_event_usage (
    tenant_id text NOT NULL,
    month_start bigint NOT NULL,
    event_count bigint NOT NULL CHECK (event_count >= 0),
    storage_bytes bigint NOT NULL CHECK (storage_bytes >= 0),
    PRIMARY KEY (tenant_id, month_start),
    CHECK (event_count <> 0 OR storage_bytes = 0)
);

-- Trigger writes are privileged but expose no callable mutation interface.
CREATE OR REPLACE FUNCTION public.eye_track_monthly_event_usage()
RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER
SET search_path = pg_catalog
AS $func$
DECLARE
    old_month bigint;
    new_month bigint;
    old_bytes bigint;
    new_bytes bigint;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        old_month := extract(epoch FROM (date_trunc('month', OLD.ingest_ts AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'))::bigint;
        old_bytes := coalesce(octet_length(OLD.payload),0)::bigint + coalesce(octet_length(OLD.dims),0)::bigint;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        new_month := extract(epoch FROM (date_trunc('month', NEW.ingest_ts AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'))::bigint;
        new_bytes := coalesce(octet_length(NEW.payload),0)::bigint + coalesce(octet_length(NEW.dims),0)::bigint;
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.tenant_id IS NOT DISTINCT FROM NEW.tenant_id
        AND old_month IS NOT DISTINCT FROM new_month THEN
        IF OLD.tenant_id IS NOT NULL AND old_month IS NOT NULL AND old_bytes <> new_bytes THEN
            UPDATE public.eye_monthly_event_usage SET storage_bytes = storage_bytes + new_bytes - old_bytes
                WHERE tenant_id = OLD.tenant_id AND month_start = old_month;
            IF NOT FOUND THEN RAISE EXCEPTION 'monthly event usage missing; rebuild required'; END IF;
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP <> 'INSERT' AND OLD.tenant_id IS NOT NULL AND old_month IS NOT NULL THEN
        UPDATE public.eye_monthly_event_usage SET event_count = event_count - 1, storage_bytes = storage_bytes - old_bytes
            WHERE tenant_id = OLD.tenant_id AND month_start = old_month;
        IF NOT FOUND THEN RAISE EXCEPTION 'monthly event usage missing; rebuild required'; END IF;
        DELETE FROM public.eye_monthly_event_usage WHERE tenant_id = OLD.tenant_id AND month_start = old_month AND event_count = 0;
    END IF;
    IF TG_OP <> 'DELETE' AND NEW.tenant_id IS NOT NULL AND new_month IS NOT NULL THEN
        INSERT INTO public.eye_monthly_event_usage (tenant_id,month_start,event_count,storage_bytes)
            VALUES (NEW.tenant_id,new_month,1,new_bytes)
            ON CONFLICT (tenant_id,month_start) DO UPDATE SET
            event_count = eye_monthly_event_usage.event_count + EXCLUDED.event_count,
            storage_bytes = eye_monthly_event_usage.storage_bytes + EXCLUDED.storage_bytes;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$func$;

REVOKE ALL ON FUNCTION public.eye_track_monthly_event_usage() FROM PUBLIC;
DROP TRIGGER IF EXISTS eye_monthly_event_usage_track ON public.events;
TRUNCATE public.eye_monthly_event_usage;
INSERT INTO public.eye_monthly_event_usage (tenant_id,month_start,event_count,storage_bytes)
SELECT tenant_id,
    extract(epoch FROM (date_trunc('month', ingest_ts AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'))::bigint,
    count(*), coalesce(sum(coalesce(octet_length(payload),0)::bigint + coalesce(octet_length(dims),0)::bigint),0)
FROM public.events WHERE tenant_id IS NOT NULL AND ingest_ts IS NOT NULL
GROUP BY 1,2;
CREATE TRIGGER eye_monthly_event_usage_track
AFTER INSERT OR UPDATE OR DELETE ON public.events
FOR EACH ROW EXECUTE FUNCTION public.eye_track_monthly_event_usage();

-- Block normal TRUNCATE on the hypertable. Chunk drops, disabled triggers,
-- direct chunk maintenance and replication-mode bypass still require rebuild.
CREATE OR REPLACE FUNCTION public.eye_reject_event_truncate()
RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog AS $func$
BEGIN
    RAISE EXCEPTION 'event TRUNCATE bypasses monthly usage; disable materialized quota and rebuild after maintenance';
END;
$func$;
REVOKE ALL ON FUNCTION public.eye_reject_event_truncate() FROM PUBLIC;
DROP TRIGGER IF EXISTS eye_monthly_event_usage_no_truncate ON public.events;
CREATE TRIGGER eye_monthly_event_usage_no_truncate
BEFORE TRUNCATE ON public.events FOR EACH STATEMENT
EXECUTE FUNCTION public.eye_reject_event_truncate();

ALTER TABLE public.eye_monthly_event_usage ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS eye_monthly_usage_tenant ON public.eye_monthly_event_usage;
CREATE POLICY eye_monthly_usage_tenant ON public.eye_monthly_event_usage
FOR SELECT TO PUBLIC USING (tenant_id = current_setting('app.tenant_id',true));
DROP POLICY IF EXISTS eye_monthly_usage_guard ON public.eye_monthly_event_usage;
CREATE POLICY eye_monthly_usage_guard ON public.eye_monthly_event_usage
AS RESTRICTIVE FOR SELECT TO PUBLIC USING (tenant_id = current_setting('app.tenant_id',true));
REVOKE ALL ON public.eye_monthly_event_usage FROM PUBLIC;
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='eye_runtime') THEN
        REVOKE ALL ON public.eye_monthly_event_usage FROM eye_runtime;
        GRANT SELECT ON public.eye_monthly_event_usage TO eye_runtime;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='eye_ingest') THEN
        REVOKE ALL ON public.eye_monthly_event_usage FROM eye_ingest;
        GRANT SELECT ON public.eye_monthly_event_usage TO eye_ingest;
    END IF;
END
$$;
COMMIT;
