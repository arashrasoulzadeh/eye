export type SharedReportTarget =
  | { kind: "none" }
  | { kind: "invalid" }
  | { kind: "report"; tenantId: string; reportId: string };

export function parseSharedReport(params: URLSearchParams): SharedReportTarget {
  if (!params.has("report_id") && !params.has("report_tenant")) return { kind: "none" };
  const ids = params.getAll("report_id");
  const tenants = params.getAll("report_tenant");
  if (ids.length !== 1 || tenants.length !== 1 || !/^[A-Za-z0-9_-]{1,128}$/.test(ids[0]) ||
      !tenants[0].trim() || new TextEncoder().encode(tenants[0]).length > 256) return { kind: "invalid" };
  return { kind: "report", tenantId: tenants[0], reportId: ids[0] };
}

export function sharedReportPath(tenantId: string, reportId: string): string {
  return `/analytics?${new URLSearchParams({ report_id: reportId, report_tenant: tenantId })}`;
}
