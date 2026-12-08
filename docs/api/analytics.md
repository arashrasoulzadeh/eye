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
