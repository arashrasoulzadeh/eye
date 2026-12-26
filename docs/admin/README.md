# Admin guide

The admin panel is a tenant-scoped workspace for querying events, monitoring live traffic, exploring funnels, and inspecting user/session activity.

## First login

1. Start the API and admin panel, or open your deployed admin URL.
2. Sign in with the server `ADMIN_KEY`/`admin_key` value.
3. Select a tenant in the sidebar. The selection is shared across pages.
4. Set **Global time** once. Event-based pages use the same range without a page reload.

![Dashboard with populated metrics](../assets/screenshots/dashboard.svg)

## Dashboards

The dashboard selector opens a shared workspace layout. Use **New dashboard** to start an empty layout or **Duplicate** to copy the current one. **Edit dashboard** lets you rename the dashboard, add or remove widgets, change their titles and widths, and reorder them. Save changes to publish the layout to other workspace members. Cancel discards the draft.

Owners and admins can change layouts. Other workspace roles can view them. If another admin saves first, reload the dashboards before applying your changes again. Layouts are shared across tenants, while event and session widgets use the sidebar tenant and time selection. Online sessions and retention use workspace-wide cached metrics. A pinned funnel requires a selected tenant.

The dashboard URL includes the selected layout ID. CSV export contains the current metric summary. Widget data is loaded only for the selected layout.

## Analytics

Start with a guided report template such as Overview, Website, Engagement, Acquisition, Commerce or Search. Templates help select relevant tracked events; they do not create missing events. Choose a tenant and global time range before interpreting results. Use advanced analytics when you need custom charts or event selections.

## Advanced analytics

Analytics accepts shareable URL parameters such as `tenant`, `events`, `time_hours`, `chart`, `aggregation`, and `group`.

```text
/analytics?tenant=<tenant-id>&events=page_view,click&time_hours=24&chart=line&aggregation=count&group=hour
```

Supported event bucket resolutions are `minute`, `10minute`, and `hour`. Persistent bucket rows are generated during ingestion and existing events are backfilled during server startup.

![Populated analytics query](../assets/screenshots/analytics.svg)

## Dimensions

Use dimension exploration to compare event properties across the selected events and time range. Start with one event type and a dimension such as country or campaign, then broaden the selection. Missing properties should be interpreted separately from known values; check the original event payload when a result is unexpected.

## Users and user profiles

Users are grouped by IP address and user agent when the event contract does not provide an explicit user ID. Select **View** on a profile to inspect its sessions, recent events, browser identity, and supplied location fields.

Location is read from `DeviceInfo` using `city`, `region`, and `country`, including nested `location` or `geo` objects. If the SDK did not send location data, the UI says **Location not provided** instead of guessing.

![Populated users page](../assets/screenshots/users.svg)

## Live stream

Use Live Stream for current activity. Start with no event filter, then narrow by tenant or event. Live counters and SSE event streams are push-based; historical charts use the persistent bucket API.

## API keys and tenant safety

- `ADMIN_KEY` is for the admin panel and administrative API routes.
- A tenant API key is for SDK ingestion and must match its tenant.
- Never commit either key to the repository or documentation examples.
- Derived/aggregated events are excluded from user-facing analytics and funnel counts.

## Troubleshooting empty charts

1. Confirm the selected tenant matches the URL `tenant` parameter.
2. Check the global time range; a short range can legitimately have no events.
3. Wait for the loading state to finish before interpreting `No data yet`.
4. Use **Refresh now** to retry the API request.
5. Verify the admin image is deployed at the release shown in the sidebar.
