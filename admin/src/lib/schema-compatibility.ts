export type SchemaCompatibility =
  | { compatible: true }
  | { compatible: false; reason: "type_narrowed" | "required_added"; path: string };

export function readSchemaCompatibility(value: unknown): SchemaCompatibility | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const r = value as Record<string, unknown>;
  if (r.compatible === true) return { compatible: true };
  if (r.compatible !== false || (r.reason !== "type_narrowed" && r.reason !== "required_added")) return null;
  if (r.path !== undefined && (typeof r.path !== "string" || (r.path !== "" && !r.path.startsWith("/")))) return null;
  return { compatible: false, reason: r.reason, path: typeof r.path === "string" ? r.path : "" };
}
