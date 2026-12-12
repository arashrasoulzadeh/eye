import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { LanguageProvider } from "@/components/LanguageContext";
import AskAnalyticsPage from "./page";

vi.mock("@/components/TenantContext", () => ({
  useTenant: () => ({tenantId:"tenant-a",loading:false}),
}));
vi.mock("@/components/TimeRangeContext", () => ({
  useTimeRange: () => ({from:0,to:3600000}),
}));

describe("AskAnalyticsPage", () => {
  afterEach(() => {vi.unstubAllGlobals();window.localStorage.removeItem("eye.admin.language");});
  it("submits a question only with the selected scope and shows the definition", async () => {
    const fetcher=vi.fn().mockResolvedValue({ok:true,json:async()=>({tenant_id:"tenant-a",from_ts:0,to_ts:3600000,kind:"sessions",event:"view",count:2})});
    vi.stubGlobal("fetch",fetcher);
    render(<AskAnalyticsPage/>);
    expect(fetcher).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button",{name:'How many sessions had "view"?'}));
    fireEvent.click(screen.getByRole("button",{name:"Ask question"}));
    expect(await screen.findByRole("status")).toHaveTextContent("Distinct sessions");
    expect(fetcher).toHaveBeenCalledWith("/api/proxy/analytics/ask",expect.objectContaining({method:"POST",body:JSON.stringify({tenant_id:"tenant-a",from_ts:0,to_ts:3600000,question:'How many sessions had "view"?'})}));
  });
  it("does not display an answer for unsupported grammar",async()=>{
    vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:false,status:400}));
    render(<AskAnalyticsPage/>);
    fireEvent.change(screen.getByLabelText("Your analytics question"),{target:{value:"unsupported"}});
    fireEvent.click(screen.getByRole("button",{name:"Ask question"}));
    expect(await screen.findByRole("alert")).toHaveTextContent("Unsupported question.");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
  it("renders Persian questions and controls immediately",()=>{
    window.localStorage.setItem("eye.admin.language","fa");
    render(<LanguageProvider><AskAnalyticsPage/></LanguageProvider>);
    expect(screen.getByRole("button",{name:'چند نشست دارای "view" بود؟'})).toBeInTheDocument();
    expect(screen.getByRole("button",{name:"طرح پرسش"})).toBeDisabled();
  });
});
