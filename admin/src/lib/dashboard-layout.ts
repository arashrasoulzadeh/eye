import type { DashboardLayout, DashboardWidget, WidgetType } from "@/lib/api";

export const WIDGETS: Record<
  WidgetType,
  { label: string; description: string; size: DashboardWidget["size"] }
> = {
  events: { label: "Events", description: "Total events in the selected range.", size: "small" },
  sessions: { label: "Sessions", description: "Total sessions in the selected range.", size: "small" },
  users: { label: "Users", description: "Estimated from distinct sessions.", size: "small" },
  online: { label: "Online sessions", description: "All tenants in the last 5 minutes.", size: "small" },
  retention: { label: "Retention", description: "All tenants · 7-day return rate", size: "small" },
  trend: { label: "Events by hour", description: "Event volume over time.", size: "wide" },
  tenants: { label: "Events by tenant", description: "Top tenants by event volume.", size: "wide" },
  top_events: {
    label: "Top events by volume",
    description: "Most frequent events in the selected range.",
    size: "wide",
  },
  technical: {
    label: "Technical metrics",
    description: "Cache age and event processing rates.",
    size: "full",
  },
  custom: {
    label: "Custom widget",
    description: "Build a metric, chart or table from a read-only query.",
    size: "wide",
  },
  funnel: { label: "Pinned funnel", description: "Conversion for the selected tenant.", size: "full" },
};

export function defaultDashboard(): DashboardLayout {
  const types: WidgetType[] = [
    "events",
    "sessions",
    "users",
    "online",
    "trend",
    "tenants",
    "top_events",
    "funnel",
  ];
  return {
    id: "overview",
    name: "Overview",
    widgets: types.map((type) => ({ id: type, type, size: WIDGETS[type].size })),
  };
}

export function makeId() {
  return globalThis.crypto?.randomUUID?.() ?? `id-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export function moveWidget(widgets: DashboardWidget[], index: number, offset: number) {
  const target = index + offset;
  if (target < 0 || target >= widgets.length) return widgets;
  const next = [...widgets];
  [next[index], next[target]] = [next[target], next[index]];
  return next;
}

export function defaultCustomConfig() {
  return {
    visualization: "bar" as const,
    sql: "SELECT type, COUNT(*) AS total FROM events GROUP BY type ORDER BY total DESC LIMIT 20",
    x: 0,
    y: 1,
    height: 240,
  };
}

export function moveWidgetTo(widgets: DashboardWidget[], source: string, target: string) {
  const from = widgets.findIndex((widget) => widget.id === source);
  const to = widgets.findIndex((widget) => widget.id === target);
  if (from < 0 || to < 0 || from === to) return widgets;
  const next = [...widgets];
  const [widget] = next.splice(from, 1);
  next.splice(to, 0, widget);
  return next;
}

export function widgetColumns(widget: DashboardWidget) {
  return widget.columns ?? (widget.size === "full" ? 12 : widget.size === "wide" ? 6 : 3);
}
