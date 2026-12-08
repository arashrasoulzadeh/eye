import { describe, expect, it } from "vitest";
import { parseSharedReport, sharedReportPath } from "./shared-report";

describe("saved report sharing", () => {
  it("encodes only the report and tenant IDs, never query contents", () => {
    const path = sharedReportPath("tenant +/ فارسی", "report-a");
    const url = new URL(path, "https://eye.example");
    expect(url.pathname).toBe("/analytics");
    expect([...url.searchParams.keys()]).toEqual(["report_id", "report_tenant"]);
    expect(parseSharedReport(url.searchParams)).toEqual({ kind: "report", tenantId: "tenant +/ فارسی", reportId: "report-a" });
  });
  it("distinguishes no link from malformed or ambiguous link", () => {
    expect(parseSharedReport(new URLSearchParams("events=click"))).toEqual({ kind: "none" });
    for (const raw of ["report_id=x", "report_tenant=a", "report_id=x&report_id=y&report_tenant=a",
      "report_id=x&report_tenant=a&report_tenant=b", "report_id=..%2Fx&report_tenant=a",
      "report_id=x&report_tenant=++", "report_id=&report_tenant=a"]) {
      expect(parseSharedReport(new URLSearchParams(raw))).toEqual({ kind: "invalid" });
    }
  });
});
