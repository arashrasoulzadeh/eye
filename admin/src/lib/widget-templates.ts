import type { CustomWidgetConfig, WidgetVisualization } from "./api";

export type WidgetTemplate = { id: string; label: string; group: string; config: CustomWidgetConfig };
type Template = WidgetTemplate;

function metric(id: string, label: string, group: string, expression: string): Template {
  return { id, label, group, config: {
    visualization: "metric", sql: `SELECT ${expression} AS total FROM events`, x: 0, y: 0,
  } };
}

function breakdown(id: string, label: string, group: string, fields: string[], visualization: WidgetVisualization = "bar"): Template {
  const dimensions = fields.join(", ");
  return { id, label, group, config: {
    visualization, sql: `SELECT ${dimensions}, COUNT(*) AS total FROM events GROUP BY ${dimensions} ORDER BY total DESC LIMIT 20`,
    x: 0, y: fields.length,
  } };
}

// Each template creates a normal custom widget whose SQL and visualization remain editable.
export const widgetTemplates: Template[] = [
  metric("total", "Event total", "Activity", "COUNT(*)"),
  metric("sessions", "Distinct sessions", "Sessions", "COUNT(DISTINCT session_id)"),
  metric("users", "Distinct users", "Audience", "COUNT(DISTINCT user_id)"),
  metric("types", "Distinct event types", "Activity", "COUNT(DISTINCT type)"),
  metric("sources", "Distinct sources", "Activity", "COUNT(DISTINCT source)"),
  metric("experiments", "Distinct experiments", "Experiments", "COUNT(DISTINCT experiment_id)"),
  breakdown("types-table", "Event types table", "Activity", ["type"], "table"),
  breakdown("types-pie", "Event type share", "Activity", ["type"], "pie"),
  breakdown("events-source", "Events by source", "Activity", ["source"]),
  breakdown("aggregated", "Aggregated event share", "Activity", ["is_aggregated"], "pie"),
  breakdown("types-source", "Event types by source", "Activity", ["source", "type"], "table"),
  breakdown("sessions-table", "Events by session", "Sessions", ["session_id"], "table"),
  breakdown("sessions-type", "Session event types", "Sessions", ["session_id", "type"], "table"),
  breakdown("users-table", "Events by user", "Audience", ["user_id"], "table"),
  breakdown("users-type", "User event types", "Audience", ["user_id", "type"], "table"),
  breakdown("users-source", "User activity by source", "Audience", ["user_id", "source"], "table"),
  breakdown("experiment", "Events by experiment", "Experiments", ["experiment_id"]),
  breakdown("variant", "Events by variant", "Experiments", ["variant"], "pie"),
  breakdown("experiment-variant", "Experiment variants", "Experiments", ["experiment_id", "variant"], "table"),
  breakdown("experiment-type", "Experiment event types", "Experiments", ["experiment_id", "type"], "table"),
  breakdown("variant-type", "Variant event types", "Experiments", ["variant", "type"], "table"),
];
