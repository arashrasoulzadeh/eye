import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { AdvancedCohortPreview } from "./AdvancedCohortPreview";
import { LanguageProvider } from "./LanguageContext";
import { api } from "@/lib/api";

vi.mock("@/lib/api",()=>({api:{eventOptions:vi.fn().mockResolvedValue([]),cohorts:{preview:vi.fn(),createAdvanced:vi.fn()}}}));
vi.mock("./TimeRangeContext",()=>({useTimeRange:()=>({from:100,to:200})}));

describe("AdvancedCohortPreview",()=>{
  beforeEach(()=>{vi.clearAllMocks();window.localStorage.clear();});
  it("runs a scoped multi-condition preview only on request",async()=>{
    vi.mocked(api.cohorts.preview).mockResolvedValue({sessions:3});
    render(<AdvancedCohortPreview tenantId="tenant-a"/>);
    expect(api.cohorts.preview).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Event name"),{target:{value:"view"}});
    fireEvent.click(screen.getByRole("button",{name:"Add event condition"}));
    fireEvent.change(screen.getAllByLabelText("Event name")[1],{target:{value:"buy"}});
    fireEvent.focus(screen.getByRole("combobox", { name: "Match conditions" }));
    fireEvent.click(screen.getByRole("option", { name: /any/i }));
    fireEvent.click(screen.getByRole("button",{name:"Preview matching sessions"}));
    await screen.findByText("Matching session count: 3");
    expect(api.cohorts.preview).toHaveBeenCalledWith("tenant-a",100,200,"any",[{event:"view",min_count:1},{event:"buy",min_count:1}],expect.any(AbortSignal));
  });
  it("rejects duplicate conditions before querying",()=>{
    render(<AdvancedCohortPreview tenantId="tenant-a"/>);
    fireEvent.change(screen.getByLabelText("Event name"),{target:{value:"view"}});
    fireEvent.click(screen.getByRole("button",{name:"Add event condition"}));
    fireEvent.change(screen.getAllByLabelText("Event name")[1],{target:{value:"view"}});
    expect(screen.getByRole("button",{name:"Preview matching sessions"})).toBeDisabled();
    expect(api.cohorts.preview).not.toHaveBeenCalled();
  });
  it("uses accessible Persian labels at first render",()=>{
    window.localStorage.setItem("eye.admin.language","fa");
    render(<LanguageProvider><AdvancedCohortPreview tenantId="tenant-a"/></LanguageProvider>);
    expect(screen.getByRole("button",{name:"پیش‌نمایش نشست‌های منطبق"})).toBeDisabled();
  });
});

describe("saved advanced cohorts",()=>{
  it("saves the fixed time bounds and exact conditions",async()=>{
    const saved={ID:"c1",TenantID:"tenant-a",Name:"Saved",EventName:"",MinCount:100001,CreatedAt:1,UpdatedAt:1};
    vi.mocked(api.cohorts.createAdvanced).mockResolvedValue(saved);
    const onSaved=vi.fn();
    render(<AdvancedCohortPreview tenantId="tenant-a" onSaved={onSaved}/>);
    fireEvent.change(screen.getByLabelText("Event name"),{target:{value:"view"}});
    fireEvent.change(screen.getByLabelText("Advanced cohort name"),{target:{value:"Saved"}});
    fireEvent.click(screen.getByRole("button",{name:"Save advanced cohort"}));
    await screen.findByText("Advanced cohort saved.");
    expect(api.cohorts.createAdvanced).toHaveBeenCalledWith("tenant-a","Saved",{version:1,from_ts:100,to_ts:200,mode:"all",conditions:[{event:"view",min_count:1}]});
    expect(onSaved).toHaveBeenCalled();
  });
});

it("saves bounded counts with a versioned rule and rejects inverted bounds", async () => {
  vi.mocked(api.cohorts.createAdvanced).mockResolvedValue({ID:"c",TenantID:"t",Name:"Range",EventName:"",MinCount:1,CreatedAt:1,UpdatedAt:1});
  render(<AdvancedCohortPreview tenantId="t"/>);
  fireEvent.change(screen.getByLabelText("Event name"), {target:{value:"click"}});
  fireEvent.change(screen.getByLabelText("Min count"), {target:{value:"3"}});
  fireEvent.change(screen.getByLabelText("Maximum count (optional)"), {target:{value:"2"}});
  expect(screen.getByRole("button",{name:"Preview matching sessions"})).toBeDisabled();
  fireEvent.change(screen.getByLabelText("Maximum count (optional)"), {target:{value:"5"}});
  fireEvent.change(screen.getByLabelText("Advanced cohort name"), {target:{value:"Range"}});
  fireEvent.click(screen.getByRole("button",{name:"Save advanced cohort"}));
  await screen.findByText("Advanced cohort saved.");
  expect(api.cohorts.createAdvanced).toHaveBeenCalledWith("t","Range",{
    version:2,from_ts:100,to_ts:200,mode:"all",conditions:[{event:"click",min_count:3,max_count:5}],
  });
});
