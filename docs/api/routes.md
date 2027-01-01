# REST and gRPC route inventory

Extracted from server route registrations. Consult handlers for HTTP methods, request schemas and additional authorization checks.

| Route | Authentication wrapper |
|---|---|
| `/leaderboards` | Tenant key; verified player for non-public boards |
| `/leaderboards/` | Tenant key; verified player for non-public boards; player key where required |
| `/players/` | Tenant key; session capability for resolve/link; player credentials where required |
| `/admin/leaderboards` | Admin or owner |
| `/admin/leaderboards/` | Admin or owner |
| `/healthz` | Public |
| `/readyz` | Public |
| `/admin-sessions` | See handler |
| `/tenants` | Admin |
| `/tenants/` | Admin |
| `/tenants/data/` | Admin |
| `/tenant-usage/` | Admin |
| `/schemas` | Admin |
| `/schemas/` | Admin |
| `/sessions` | Tenant key for POST; otherwise admin |
| `/intelligence/users` | Admin |
| `/compliance/erase` | Admin |
| `/events` | Admin |
| `/events/` | Admin |
| `/query` | Admin |
| `/query-explorer` | Admin session |
| `/analytics/journeys` | Admin |
| `/analytics/funnel` | Admin |
| `/analytics/funnel/pinned` | Admin |
| `/analytics/funnel/suggested` | Admin |
| `/analytics/ask` | Admin |
| `/analytics/calculated-metric` | Admin |
| `/analytics/retention` | Admin |
| `/analytics/views` | Admin |
| `/analytics/views/` | Admin |
| `/analytics/session-events` | Admin |
| `/analytics/devices` | Admin |
| `/analytics/top-n` | Admin |
| `/analytics/sliding-window` | Admin |
| `/analytics/distinct-sessions` | Admin |
| `/analytics/percentiles` | Admin |
| `/analytics/geography` | Admin |
| `/analytics/buckets` | Admin |
| `/export/events` | Admin |
| `/cohorts` | Admin |
| `/cohorts/preview` | Admin |
| `/cohorts/` | Admin |
| `/aggregations` | Admin |
| `/aggregations/` | Admin |
| `/aggregations/export` | Admin |
| `/experiments` | Admin |
| `/experiments/` | Admin |
| `/feature-flags` | Admin |
| `/settings` | Admin |
| `/ingest` | Tenant key and session capability, or admin |
| `/ingest/stream` | Tenant key and session capability, or admin |
| `/ingest/receipts` | Tenant-scoped durable receipt lookup (POST, tenant key and session capability) |
| `/aggregate-counts` | Admin |
| `/compression/assessment` | Admin session |
| `/compression/prune` | Owner role |
| `/metrics` | Admin |
| `/slo` | Admin |
| `/admin/dashboard-layouts` | Workspace read; owner or admin write |
| `/dashboard-cache` | Admin |
| `/questions` | See handler |
| `/questions/` | See handler |
| `/event-options` | Admin |
| `/live-counters` | Admin |
| `/live-session` | Admin |
| `/live-events` | Admin |
| `/metrics/prometheus` | See handler |
| `/alerts` | Admin |
| `/alerts/` | Admin |
| `/webhooks/dead-letter` | Admin |
| `/webhooks/dead-letter/` | Admin; POST replay for a dead letter |
| `/replay` | Admin |
| `/audit-log` | Admin |
| `/admin-users` | Admin session |
| `/admin-users/` | Admin session |
| `/admin-users/accept` | See handler |
| `/admin-teams` | Admin session |
| `/admin-teams/` | Admin session |
| `/anomalies` | Admin |

## gRPC

- `CreateSession`
- `Ingest`
- `IngestStream`
- `QueryStream`
- `LiveCounters`
