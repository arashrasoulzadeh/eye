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
  it.each([
    {tenant_id:"tenant-b"}, {from_ts:1}, {to_ts:3600001},
    {kind:"events"}, {kind:"unknown"}, {event:"other"}, {event:null},
    {count:-1}, {count:0.5}, {count:"2"}, {count:Number.MAX_SAFE_INTEGER+1},
  ])("rejects mismatched or invalid response %j",async(changes)=>{
    const answer={tenant_id:"tenant-a",from_ts:0,to_ts:3600000,kind:"sessions",event:"view",count:2,...changes};
    vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>answer}));
    render(<AskAnalyticsPage/>);
    fireEvent.click(screen.getByRole("button",{name:'How many sessions had "view"?'}));
    fireEvent.click(screen.getByRole("button",{name:"Ask question"}));
    expect(await screen.findByRole("alert")).toHaveTextContent("Analytics answer unavailable.");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
  it("accepts a zero-count Persian answer with the requested scope",async()=>{
    window.localStorage.setItem("eye.admin.language","fa");
    vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>({tenant_id:"tenant-a",from_ts:0,to_ts:3600000,kind:"sessions",event:"view",count:0})}));
    render(<LanguageProvider><AskAnalyticsPage/></LanguageProvider>);
    fireEvent.click(screen.getByRole("button",{name:'چند نشست دارای "view" بود؟'}));
    fireEvent.click(screen.getByRole("button",{name:"طرح پرسش"}));
    expect(await screen.findByRole("status")).toHaveTextContent("tenant-a");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
  it("renders Persian questions and controls immediately",()=>{
    window.localStorage.setItem("eye.admin.language","fa");
    render(<LanguageProvider><AskAnalyticsPage/></LanguageProvider>);
    expect(screen.getByRole("button",{name:'چند نشست دارای "view" بود؟'})).toBeInTheDocument();
    expect(screen.getByRole("button",{name:"طرح پرسش"})).toBeDisabled();
  });
});

describe("identified user question", () => {
  afterEach(() => {vi.unstubAllGlobals();window.localStorage.removeItem("eye.admin.language");});
  it("shows a separate definition for distinct stored user IDs", async () => {
    const fetcher=vi.fn().mockResolvedValue({ok:true,json:async()=>({tenant_id:"tenant-a",from_ts:0,to_ts:3600000,kind:"users",event:"view",count:2})});
    vi.stubGlobal("fetch",fetcher);
    render(<AskAnalyticsPage/>);
    fireEvent.click(screen.getByRole("button",{name:'How many identified users had "view"?'}));
    fireEvent.click(screen.getByRole("button",{name:"Ask question"}));
    const result=await screen.findByRole("status");
    expect(result).toHaveTextContent("Distinct identified users");
    expect(result).toHaveTextContent("User counts exclude empty user IDs and do not estimate distinct people.");
    expect(fetcher).toHaveBeenCalledWith("/api/proxy/analytics/ask",expect.objectContaining({body:JSON.stringify({tenant_id:"tenant-a",from_ts:0,to_ts:3600000,question:'How many identified users had "view"?'})}));
  });
  it("offers the exact Persian identified-user question", () => {
    window.localStorage.setItem("eye.admin.language","fa");
    render(<LanguageProvider><AskAnalyticsPage/></LanguageProvider>);
    expect(screen.getByRole("button",{name:'چند کاربر دارای شناسه رویداد "view" داشتند؟'})).toBeInTheDocument();
  });
});
