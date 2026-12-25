/** The single route registry for the sidebar, page search and top bar. */
type NavigationItem = { href: string; label: string };
type NavigationGroup = { label: string; items: readonly NavigationItem[] };

export const DASHBOARD: NavigationItem = { href: "/dashboard", label: "Dashboard" };

export const NAVIGATION_GROUPS: readonly NavigationGroup[] = [
  {
    label: "Analysis",
    items: [
      { href: "/analytics", label: "Analytics" },
      { href: "/query", label: "Query Explorer" },
      { href: "/dimensions", label: "Dimensions Explorer" },
      { href: "/analytics/funnel", label: "Funnels" },
      { href: "/analytics/retention", label: "Retention" },
      { href: "/analytics/journeys", label: "Session journeys" },
      { href: "/analytics/calculated-metrics", label: "Calculated metrics" },
      { href: "/analytics/ask", label: "Ask analytics" },
      { href: "/graphs", label: "Graphs" },
      { href: "/questions", label: "Questions" },
    ],
  },
  {
    label: "Activity",
    items: [
      { href: "/stream", label: "Live Stream" },
      { href: "/events", label: "Events" },
      { href: "/sessions", label: "Sessions" },
      { href: "/users", label: "Users" },
      { href: "/intelligence", label: "Intelligence" },
      { href: "/leaderboards", label: "Leaderboards" },
    ],
  },
  {
    label: "Product",
    items: [
      { href: "/cohorts", label: "Cohorts" },
      { href: "/feature-flags", label: "Feature Flags" },
      { href: "/experiments", label: "Experiments" },
      { href: "/schemas", label: "Schemas" },
      { href: "/test-event", label: "Test Event" },
      { href: "/cdn-test", label: "CDN Test" },
    ],
  },
  {
    label: "Operations",
    items: [
      { href: "/health", label: "Health Center" },
      { href: "/operations", label: "Operations" },
      { href: "/alerts", label: "Alerts" },
      { href: "/anomalies", label: "Anomalies" },
      { href: "/dead-letters", label: "Dead Letters" },
      { href: "/replay", label: "Replay" },
      { href: "/slo", label: "SLO & Error Budget" },
      { href: "/compression", label: "Compression & Storage" },
      { href: "/aggregations", label: "Aggregations" },
    ],
  },
  {
    label: "Administration",
    items: [
      { href: "/tenants", label: "Tenants" },
      { href: "/admin-users", label: "Admin Users" },
      { href: "/admin-teams", label: "Admin Teams" },
      { href: "/audit-log", label: "Audit Log" },
      { href: "/settings", label: "Settings" },
    ],
  },
];

export const NAVIGATION_ITEMS = [DASHBOARD, ...NAVIGATION_GROUPS.flatMap(group => group.items)];

/** Most specific match wins; detail pages retain their parent resource. */
export function navigationItemForPath(pathname: string) {
  return NAVIGATION_ITEMS.reduce<NavigationItem | undefined>((best, item) => {
    const matches = pathname === item.href || pathname.startsWith(item.href + "/");
    return matches && (!best || item.href.length > best.href.length) ? item : best;
  }, undefined);
}
