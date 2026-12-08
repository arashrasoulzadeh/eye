-- Provision once on a separate PostgreSQL analytics destination as its owner.
-- The loader role needs USAGE on this schema and SELECT/INSERT/UPDATE/DELETE
-- on this table; it does not need ownership or privileges on Eye's database.
CREATE SCHEMA IF NOT EXISTS eye_warehouse;
CREATE TABLE IF NOT EXISTS eye_warehouse.events (
    source_id text NOT NULL CHECK (source_id ~ '^[0-9a-f]{64}$'),
    tenant_id text NOT NULL,
    event_id text NOT NULL,
    client_ts bigint NOT NULL CHECK (client_ts >= 0),
    event_name text NOT NULL,
    record jsonb NOT NULL,
    PRIMARY KEY (source_id, tenant_id, event_id),
    CHECK (record->>'TenantID' IS NOT DISTINCT FROM tenant_id),
    CHECK (record->>'EventID' IS NOT DISTINCT FROM event_id),
    CHECK (record->>'EventName' IS NOT DISTINCT FROM event_name),
    CHECK ((record->>'ClientTS')::bigint IS NOT DISTINCT FROM client_ts)
);
CREATE INDEX IF NOT EXISTS eye_warehouse_events_scope_time
    ON eye_warehouse.events (source_id, tenant_id, client_ts);
