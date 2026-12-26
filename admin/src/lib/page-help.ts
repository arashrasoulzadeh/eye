import { navigationItemForPath } from "./navigation";

const HELP: Record<string, string> = {
  "/dashboard": "Arrange widgets, create custom charts and tables, and save dashboard layouts.",
  "/analytics": "Choose events, grouping and a time range to build and share a report.",
  "/query": "Run read-only queries within the selected tenant and inspect or export results.",
  "/dimensions": "Explore dimensions, compare groups and inspect the underlying events.",
  "/analytics/funnel": "Order event stages, run a funnel and pin it for the selected tenant.",
  "/analytics/retention": "Compare returning cohorts by daily or weekly intervals.",
  "/analytics/journeys": "Explore common event paths and select a branch to inspect the next step.",
  "/analytics/calculated-metrics": "Define, preview and save calculated metrics for reports.",
  "/analytics/ask": "Ask a supported count question for the selected tenant and time range.",
  "/graphs": "Load saved questions as charts using the selected tenant and time range.",
  "/questions": "Create and manage saved event questions and their chart settings.",
  "/stream": "Watch recent events live. Pause polling to inspect a row, and resume to refresh.",
  "/events": "Filter events and inspect their payload, dimensions and linked sessions.",
  "/sessions": "Browse sessions and open one to inspect its journey and events.",
  "/users": "Explore user activity and open profiles for recent events and sessions.",
  "/intelligence": "Review profiles and labels, run training, evaluate models and monitor data quality.",
  "/leaderboards": "Configure scoring rules, preview standings and review player moderation.",
  "/cohorts": "Save cohort rules and materialize them to refresh the membership snapshot.",
  "/feature-flags": "Create and toggle feature flags for the selected tenant.",
  "/experiments": "Configure experiment variants and assign sessions to variants.",
  "/schemas": "Register immutable schema versions and inspect their definitions.",
  "/test-event": "Send a real test event to a development tenant and inspect the response.",
  "/cdn-test": "Verify the SDK script and ingest endpoint with a disposable tenant key.",
  "/health": "Review availability, anomalies and delivery backlog, then open the relevant resource.",
  "/operations": "Review recent operational records and refresh materialized aggregations.",
  "/alerts": "Configure alert rules and test destinations before enabling delivery.",
  "/anomalies": "Inspect unusual event volumes and the evidence behind each score.",
  "/dead-letters": "Inspect failed deliveries before replaying or deleting their stored payloads.",
  "/replay": "Replay retained events only after checking the tenant and range. New operations create additional events.",
  "/slo": "Review process availability and the remaining error budget since startup.",
  "/compression": "Inspect storage inventory and compression recommendations before pruning payloads.",
  "/aggregations": "Create aggregation rules and backfill them to emit derived events.",
  "/tenants": "Manage tenants and open a tenant for quotas, usage and key rotation.",
  "/admin-users": "Manage admin authorization and workspace roles. Authentication uses the configured identity provider.",
  "/admin-teams": "Organize existing admin users into teams with membership roles.",
  "/audit-log": "Filter administrative actions and inspect the complete stored record.",
  "/settings": "Update retention and ingest limits. Changes take effect through the running services."
};

export function pageHelp(pathname: string): string {
  const item = navigationItemForPath(pathname);
  return (item && HELP[item.href]) || "Use the navigation to explore the admin workspace.";
}
