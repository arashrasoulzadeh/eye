import { describe, expect, it, vi, beforeEach } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { SDKSetupDiagnostics } from "./SDKSetupDiagnostics";
import { api } from "@/lib/api";
import { LanguageProvider } from "./LanguageContext";

vi.mock("@/lib/api", () => ({ api: { events: { list: vi.fn() } } }));
const row = { EventID:"e1", TenantID:"tenant-a", SessionID:"session-a", EventName:"setup_check", ClientTS:Date.now(), IngestTS:"", Payload:"{}", Dims:"{}", Source:"client", IsAggregated:false, AggregationID:"" };

function fill() {
  fireEvent.change(screen.getByLabelText("SDK session ID"),{target:{value:"session-a"}});
  fireEvent.change(screen.getByLabelText("Expected event name"),{target:{value:"setup_check"}});
}
describe("SDKSetupDiagnostics", () => {
  beforeEach(() => { vi.clearAllMocks(); window.localStorage.clear(); });
  it("does not query until the user supplies scope and requests a check", async () => {
    vi.mocked(api.events.list).mockResolvedValue([{...row,ClientTS:Date.now()}]);
    render(<SDKSetupDiagnostics tenantId="tenant-a" />);
    expect(api.events.list).not.toHaveBeenCalled();
    expect(screen.getByRole("button",{name:"Check SDK event"})).toBeDisabled();
    fill();
    fireEvent.click(screen.getByRole("button",{name:"Check SDK event"}));
    await screen.findByText("Matching raw event observed.");
    expect(api.events.list).toHaveBeenCalledWith(expect.objectContaining({tenant_id:"tenant-a",session_id:"session-a",event_name:"setup_check",fresh:true,limit:20}));
    expect(screen.getByText("e1")).toBeInTheDocument();
  });
  it("distinguishes a read failure from a missing observation", async () => {
    vi.mocked(api.events.list).mockRejectedValueOnce(new Error("network"));
    render(<SDKSetupDiagnostics tenantId="tenant-a" />);
    fill();
    fireEvent.click(screen.getByRole("button",{name:"Check SDK event"}));
    await screen.findByRole("alert");
    expect(screen.getByRole("alert")).toHaveTextContent("SDK check unavailable.");
    expect(screen.queryByText("No matching raw event in this sample.")).not.toBeInTheDocument();
  });
  it("discards pending results when the input changes", async () => {
    let finish!: (value: typeof row[])=>void;
    vi.mocked(api.events.list).mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve;}));
    render(<SDKSetupDiagnostics tenantId="tenant-a" />);
    fill();
    fireEvent.click(screen.getByRole("button",{name:"Check SDK event"}));
    fireEvent.change(screen.getByLabelText("SDK session ID"),{target:{value:"another"}});
    await act(async () => { finish([{...row,ClientTS:Date.now()}]); });
    expect(screen.queryByText("Matching raw event observed.")).not.toBeInTheDocument();
  });
  it("renders Persian labels on the first render when selected", () => {
    window.localStorage.setItem("eye.admin.language","fa");
    render(<LanguageProvider><SDKSetupDiagnostics tenantId="tenant-a" /></LanguageProvider>);
    expect(screen.getByLabelText("شناسه نشست SDK")).toBeInTheDocument();
    expect(screen.getByRole("button",{name:"بررسی رویداد SDK"})).toBeDisabled();
  });
});

describe("SDK guide navigation", () => {
  const links = [
    ["Web / JavaScript", "docs/sdk/web-sdk.md", "docs/sdk/web-sdk.fa.md"],
    ["Go", "docs/sdk/go-sdk.md", "docs/sdk/go-sdk.fa.md"],
    ["Python", "sdk-python/README.md", "sdk-python/README.md#فارسی"],
    ["Node.js", "sdk-node/README.md", "sdk-node/README.md#فارسی"],
    ["React Native", "sdk-react-native/README.md", "sdk-react-native/README.md#فارسی"],
    ["Flutter", "sdk-flutter/README.md", "sdk-flutter/README.md#فارسی"],
    ["Android / Kotlin", "sdk-android/README.md", "sdk-android/README.md#فارسی"],
    ["Swift / iOS", "sdk-swift/README.md", "sdk-swift/README.md#فارسی"],
  ];
  for (const language of ["en", "fa"]) {
    it("links all eight SDK guides in " + language, () => {
      window.localStorage.setItem("eye.admin.language", language);
      try {
        render(<LanguageProvider><SDKSetupDiagnostics tenantId="tenant-a" /></LanguageProvider>);
        for (const [label, en, fa] of links) {
          expect(screen.getByRole("link", { name: label })).toHaveAttribute("href",
            "https://github.com/arashrasoulzadeh/eye/blob/main/" + (language === "fa" ? fa : en));
        }
        expect(screen.queryByText("راهنماهای وب و Go به فارسی موجودند؛ سایر راهنماهای SDK انگلیسی هستند.")).not.toBeInTheDocument();
      } finally { window.localStorage.removeItem("eye.admin.language"); }
    });
  }
});
