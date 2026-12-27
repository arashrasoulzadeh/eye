# Analytics API

All routes below are registered with admin authentication. Supply tenant_id. Time bounds are Unix milliseconds.

| Route | HTTP | Parameters and behavior |
|---|---|---|
| `/analytics/funnel` | POST | JSON tenant_id, steps (nonempty), from_ts, to_ts |
| `/analytics/funnel/pinned` | GET / POST / DELETE | Read, replace or clear pinned funnel; name and two distinct steps required for POST |
| `/analytics/funnel/suggested` | GET | tenant_id, from_ts, to_ts |
| `/analytics/retention` | GET | granularity daily (default) or weekly; from_ts, to_ts |
| `/analytics/views` | GET / POST | List or save view model; tenant_id required |
| `/analytics/session-events` | GET | Events per session |
| `/analytics/devices` | GET | Device breakdown |
| `/analytics/top-n` | GET | event_name, limit (default 10) |
| `/analytics/sliding-window` | GET | event_name required; window_seconds defaults to 60 |
| `/analytics/distinct-sessions` | GET | event_name; returns distinct_sessions |
| `/analytics/percentiles` | GET | Session event percentiles |
| `/analytics/geography` | GET | dimension defaults to country |
| `/analytics/buckets` | GET | event_name, bucket (default hour), increasing from_ts and to_ts required |

`GET /analytics/views/{id}?tenant_id=...` returns one saved report using both the ID and tenant ID. A wrong tenant, unknown ID or deleted report returns 404; duplicate or missing tenant parameters return 400. Responses are not cacheable. The same registered subpath also supports tenant-scoped PUT and DELETE, subject to existing workspace write permissions. A shared link does not grant authorization; workspace readers retain their existing access to tenant data. Individual tenant membership roles are not introduced by this feature.

Example funnel:

```json
{"tenant_id":"example","steps":["page_view","purchase"],"from_ts":1700000000000,"to_ts":1700086400000}
```


## Calculated metrics

`GET /analytics/calculated-metric` requires admin authentication, `tenant_id`, inclusive `from_ts`/`to_ts` in Unix milliseconds (at most 31 days), `left_event`, `right_event`, `left_kind`, `right_kind` (`events`, `sessions` or `users`), and `operation` (`sum`, `difference`, `ratio`, `percent`). Both counts use retained nonaggregated events in one database read; session and user counts exclude empty IDs. The response has `left`, `right` and `value`; division by zero returns `null`. Percent means left/right × 100, not an ordered funnel conversion rate. Invalid definitions return 400, read failures 503. Reusable definitions are tenant-scoped saved views with `kind=calculated-metric-v1`; existing workspace write permissions apply. The UI uses the global tenant and time-range selectors.


## Advanced cohort preview

`GET /cohorts/preview?tenant_id=example&from_ts=0&to_ts=1000&mode=all&event=view&min_count=2&event=purchase&min_count=1` returns `{ "sessions": n }`. Each of one to five distinct event names has an integer minimum count (1–100,000), paired by parameter order. `all` requires every condition; `any` requires at least one. Conditions do not require a sequence. Inclusive millisecond bounds span at most 31 days; only retained nonaggregated events with nonempty session IDs are counted. The authenticated request applies exact tenant scope and existing PostgreSQL tenant context, with a five-second shared read budget. Invalid input returns 400, read failures 503. The preview itself does not expose session IDs, save rules or change membership. To save an advanced cohort, POST `/cohorts` with `tenant_id`, `name` and `rule` containing `version:1`, `from_ts`, `to_ts`, `mode` and `conditions` (objects with `event` and `min_count`). Do not supply legacy event/count fields together with `rule`. Advanced cohorts use fixed inclusive time bounds; both manual and background refresh use the same raw-event matching predicate as preview. Advanced membership refresh, reads and deletion require the exact `tenant_id` query parameter; unknown or mismatched scope returns 404. Refreshes are atomic, limited to 20,000 matching sessions and ten seconds; oversized results return 422 and failures preserve the previous snapshot. Existing legacy cohort rules remain supported. Stop older cohort workers and run schema migrations before enabling new rules; mixed-version materialization is unsupported.


## Ask analytics

The authenticated read-only `POST /analytics/ask` accepts a single JSON object (4 KiB maximum) with exactly four case-sensitive, non-null members: `tenant_id`, inclusive Unix millisecond `from_ts` and `to_ts` (maximum 31 days), and `question`. Duplicate members (including escaped aliases), unknown or missing fields, invalid UTF-8 bytes and trailing JSON are rejected. The byte limit is checked before decoding. The supported grammar is deliberately restricted to `How many events named "view"?`, `How many sessions had "view"?`, `How many identified users had "view"?` and their Persian equivalents `چند رویداد با نام "view"؟`, `چند نشست دارای "view" بود؟` and `چند کاربر دارای شناسه رویداد "view" داشتند؟`. Replace view with an exact event name. The result echoes the tenant, bounds, parsed kind and event, and returns count. Counts include retained nonaggregated events only; session counts exclude empty session IDs. The `users` result counts distinct nonempty stored event `user_id` values in the same scope, not inferred or distinct people. Anonymous events, aggregated events and events outside the tenant, time bounds or exact event name are excluded; multiple matching sessions with the same stored user ID count once. Event names are bound parameters, not executable SQL. No external language model or arbitrary query execution is used. Unsupported questions or invalid scope return 400, oversized bodies 413, read failure 503. Responses are not cacheable. Workspace authorization and existing PostgreSQL tenant context apply. This initial feature does not handle arbitrary natural language, relative dates, funnels or cross-tenant questions.

Ask analytics also accepts `What was the average number of events per session?` and `میانگین تعداد رویداد در هر نشست چقدر بود؟`. For this question, `kind` is `events_per_session`, `count` is the number of retained nonaggregated events with a nonempty session ID, and `sessions` is the distinct count of those IDs. Divide count by sessions for the average. A zero denominator has no defined average. The same tenant and time restrictions apply.

Saved report links include a tenant ID and report ID. The API requires both
to retrieve or modify a saved view. Workspace roles control reads and writes.
Workspace roles do not currently define per-user tenant membership, so a link
does not grant access and tenant filtering does not restrict a workspace
user to a subset of tenants. Ask analytics and schema compatibility previews
are explicitly read-only POST requests available to workspace readers.
