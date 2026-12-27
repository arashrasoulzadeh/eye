# Administration and operations handbook

## Alerts

`/alerts`

Select tenant and event, rule type, window in seconds, count threshold, optional dimension key and destination. Create, edit, enable or disable, or delete rules. Verify the destination before enabling. Send test delivers a marked notification to the saved destination without changing the rule's last-fired state.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/alerts/page.tsx)

## Cohorts

`/cohorts`

Choose tenant, name, event and minimum count. Create the cohort, materialize membership and inspect the result; remove obsolete cohorts.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/cohorts/page.tsx)

## Experiments

`/experiments`

Choose tenant, name, comma-separated variants and traffic allocation. Create or edit experiments. Use experiment ID and session ID to assign a variant. Assignment is not proof of statistical significance.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/experiments/page.tsx)

## Feature flags

`/feature-flags`

Select tenant and flag key, then create or update its enabled state. Delete obsolete flags only after checking consumers.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/feature-flags/page.tsx)

## Aggregations

`/aggregations`

Set tenant, name, JSON rule, output event, threshold and window. Create or edit definitions, refresh or backfill results. Distinguish derived events from raw events.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/aggregations/page.tsx)

## Operations

`/operations`

Inspect flags, aggregations, anomalies, audit records and dead letters. Select tenant scope and review recent records before refreshing aggregations or changing flags.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/operations/page.tsx)

## Compression

`/compression`

Inspect storage inventory, event types, age groups, indexes and estimated savings. Treat pruning as destructive; verify retention requirements and backups first.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/compression/page.tsx)

## Dead letters

`/dead-letters`

Filter failed deliveries by URL, ID or error and inspect payload, attempts and last error. Correct the destination before replay; delete only when no longer needed.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/dead-letters/page.tsx)

## Schemas

`/schemas`

Select tenant, schema name and JSON definition. Register the schema and inspect the resulting list. Validate representative payloads before changing ingestion policy.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/schemas/page.tsx)

## Admin teams

`/admin-teams`

Create a team, select it, add users with team roles, update team details or remove membership. Review access before deleting a team.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/admin-teams/page.tsx)

## Admin users

`/admin-users`

Create or invite a user with email, name, role and status. Protect invitation tokens. Edit or remove accounts after reviewing access requirements.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/admin-users/page.tsx)

## Settings

`/settings`

Review retention hours and ingestion rate limit in events per second. Save only after evaluating data retention and traffic requirements.

[Page source](https://github.com/arashrasoulzadeh/eye/blob/main/admin/src/app/%28dashboard%29/settings/page.tsx)


## SDK setup diagnostics

Open a development tenant’s detail page. Select the SDK guide, configure your endpoint and tenant API key in your application, establish a session, send a permitted test event and flush. Enter the session ID and exact event name in the read-only diagnostic; never enter credentials. It uses a fresh, tenant- and session-scoped query for at most 20 matching rows with client timestamps in the last hour. It confirms an exact nonaggregated event only. A missing observation may indicate a queued event, client clock skew, schema rejection, retention or an incorrect scope; it is not proof of delivery failure. The check is independent of the global time range. All eight SDK guides have localized entry points: Web and Go use separate Persian editions, and the six other SDKs link directly to their Persian quick-start sections. Those bilingual READMEs still contain English technical material.


### Advanced cohort preview

On the Cohorts page, add up to five distinct event names and minimum counts, select all (AND) or any (OR), and preview the number of matching sessions in the global time range (maximum 31 days). The preview is an exploratory count of retained raw events, not a funnel. Enter a name and choose Save advanced cohort to persist the current fixed time bounds and conditions. Use Materialize to refresh membership immediately; the existing background job also recomputes it. A saved rule does not follow subsequent changes to the global time range. Legacy single-event rules remain supported. An oversized or failed advanced refresh preserves the previous membership snapshot.

## Investigating an anomaly

Open `/anomalies` and expand **Investigation evidence** next to a flagged event. The panel shows the observed count, mean of the exact prior sampled buckets, detector threshold, UTC snapshot times and individual baseline counts. These are aggregate snapshot deltas for that tenant/event pair, not raw event timestamps or the global time-range selection. A flat baseline flags any deviation; the displayed z-score uses an epsilon in this special case, not a calibrated confidence.

For increases, check traffic changes and recently added or duplicated instrumentation. For decreases flagged against a flat baseline, check SDK delivery, collector health and disabled instrumentation. These are suggested checks, not inferred or proven causes. Confirm the explanation against independent operational evidence. Re-sampling the same bucket now computes its full delta against the preceding bucket; this does not repair historical samples, remove all sampling artifacts or guarantee multi-replica sampling coordination. Older servers without evidence show an unavailable message.

## Teams delivery

Select Teams workflow in the alert editor and enter the HTTPS URL of a Teams webhook workflow configured to post the received Adaptive Card to the desired channel. Treat the URL as a secret. The service sends an Adaptive Card message envelope and uses the existing retry and dead-letter path. Test delivery in your tenant before relying on it. Microsoft retired connector-based Incoming Webhooks in May 2026. See [Microsoft’s Teams webhook guidance](https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook).

Advanced cohort conditions support an optional maximum event count. Rules with an upper bound use version 2 and require an updated server; preview and materialization use the same predicate.
