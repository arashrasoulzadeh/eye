export type OperationPanel = "flags" | "aggregations" | "anomalies" | "deadLetters" | "audit";
export function operationSummary(panel: OperationPanel, value: unknown): { title: string; detail: string } {
  const row = value && typeof value === "object" ? value as Record<string, unknown> : {};
  const text = (v: unknown) => typeof v === "string" || typeof v === "number" ? String(v).slice(0, 160) : "—";
  switch (panel) {
    case "flags": return { title: text(row.Key ?? row.key), detail: row.Enabled ?? row.enabled ? "Enabled" : "Disabled" };
    case "aggregations": return { title: text(row.Name ?? row.name), detail: text(row.OutputEvent ?? row.output_event) };
    case "anomalies": return { title: text(row.event_name), detail: text(row.tenant_id) + " · " + text(row.count) };
    case "deadLetters": return { title: text(row.ID ?? row.id), detail: text(row.Attempts ?? row.attempts) };
    case "audit": return { title: text(row.Action ?? row.action), detail: text(row.Resource ?? row.resource) };
  }
}
