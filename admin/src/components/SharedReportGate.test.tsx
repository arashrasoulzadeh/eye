import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { SharedReportGate } from "./SharedReportGate";
import { api } from "@/lib/api";

const scope = vi.hoisted(() => ({ tenantId: "a", loading: false, tenants: [{ID:"a",Name:"A"},{ID:"b",Name:"B"}], setTenantId: vi.fn() }));
vi.mock("./TenantContext", () => ({ useTenant: () => scope }));
vi.mock("@/lib/api", () => ({ api: { analytics: { view: vi.fn() } } }));
const target = { kind: "report" as const, tenantId:"a",reportId:"report-a" };
const report = {id:"report-a",tenant_id:"a",name:"Shared",query:'{"kind":"guided-report-v1","template":"Overview"}',created_at:1,updated_at:1};
const renderReport = (query:string) => <p>{query}</p>;

describe("SharedReportGate", () => {
  beforeEach(() => { vi.clearAllMocks(); scope.tenantId="a"; scope.loading=false; });
  it("reads a report only in its selected tenant", async () => {
    vi.mocked(api.analytics.view).mockResolvedValue(report);
    render(<SharedReportGate target={target} renderReport={renderReport} />);
    await screen.findByText(report.query);
    expect(api.analytics.view).toHaveBeenCalledWith("a","report-a",expect.any(AbortSignal));
  });
  it("requires explicit tenant selection before requesting the report", () => {
    scope.tenantId="b";
    render(<SharedReportGate target={target} renderReport={renderReport} />);
    expect(api.analytics.view).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button",{name:"Switch to report tenant"}));
    expect(scope.setTenantId).toHaveBeenCalledWith("a");
  });
  it("does not render a response for a different tenant or report", async () => {
    vi.mocked(api.analytics.view).mockResolvedValue({...report,tenant_id:"b"});
    render(<SharedReportGate target={target} renderReport={renderReport} />);
    await waitFor(()=>expect(screen.getByRole("alert")).toHaveTextContent("Shared report unavailable."));
    expect(screen.queryByText(report.query)).not.toBeInTheDocument();
  });
  it("does not read malformed links", () => {
    render(<SharedReportGate target={{kind:"invalid"}} renderReport={renderReport} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Invalid report link.");
    expect(api.analytics.view).not.toHaveBeenCalled();
  });
});
