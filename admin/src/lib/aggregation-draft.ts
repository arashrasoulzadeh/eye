export function validateAggregationDraft(rule: string, window: string): string | null {
  let parsed: unknown;
  try { parsed = JSON.parse(rule); } catch { return "Rule must be valid JSON."; }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) ||
      typeof (parsed as Record<string, unknown>).event_name !== "string" ||
      !((parsed as Record<string, string>).event_name).trim()) return "Rule must include a nonempty event_name.";
  if (!["1m", "1h", "1d"].includes(window.trim())) return "Choose a supported window.";
  return null;
}
