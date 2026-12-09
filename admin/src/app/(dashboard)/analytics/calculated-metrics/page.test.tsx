import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { LanguageProvider } from "@/components/LanguageContext";
import CalculatedMetricsPage from "./page";
import { api } from "@/lib/api";

vi.mock("@/components/TenantContext", () => ({
  useTenant: () => ({ tenantId: "tenant-a", loading: false }),
}));
vi.mock("@/components/TimeRangeContext", async () => ({
  ...await vi.importActual<typeof import("@/components/TimeRangeContext")>("@/components/TimeRangeContext"),
  useTimeRange: () => ({ from: 0, to: 3600000, hours: "1" }),
}));
vi.mock("@/lib/api", () => ({
  api: { analytics: { views: vi.fn(), deleteView: vi.fn(), saveView: vi.fn(), calculatedMetric: vi.fn() } },
}));

const query = JSON.stringify({ kind: "calculated-metric-v1", left_event: "view",
  right_event: "purchase", left_kind: "events", right_kind: "events", operation: "ratio" });
const saved = [
  { id: "m1", tenant_id: "tenant-a", name: "Purchase rate", query, created_at: 1, updated_at: 1 },
  { id: "m2", tenant_id: "tenant-a", name: "Other metric", query, created_at: 1, updated_at: 1 },
];

describe("saved metric confirmation", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.analytics.views).mockResolvedValue(saved);
    vi.mocked(api.analytics.deleteView).mockResolvedValue(undefined);
  });

  it("uses a named, keyboard-dismissible confirmation and deletes only the selected tenant metric", async () => {
    const user = userEvent.setup();
    render(<CalculatedMetricsPage />);
    const trigger = await screen.findByRole("button", { name: "Delete: Purchase rate" });
    await user.click(trigger);
    const dialog = screen.getByRole("dialog", { name: "Delete this saved metric?" });
    expect(dialog).toHaveAccessibleDescription("Metric name: Purchase rate");
    expect(within(dialog).getByRole("button", { name: "Cancel" })).toHaveFocus();
    expect(api.analytics.deleteView).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
    expect(api.analytics.deleteView).not.toHaveBeenCalled();

    await user.click(trigger);
    await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(api.analytics.deleteView).toHaveBeenCalledWith("tenant-a", "m1"));
    expect(api.analytics.deleteView).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("localizes the delete trigger and confirmation immediately in Persian", async () => {
    window.localStorage.setItem("eye.admin.language", "fa");
    try {
      const user = userEvent.setup();
      render(<LanguageProvider><CalculatedMetricsPage /></LanguageProvider>);
      await user.click(await screen.findByRole("button", { name: "حذف: Purchase rate" }));
      const dialog = screen.getByRole("dialog", { name: "این شاخص ذخیره‌شده حذف شود؟" });
      expect(within(dialog).getByRole("button", { name: "لغو" })).toHaveFocus();
      expect(within(dialog).getByRole("button", { name: "حذف" })).toBeInTheDocument();
      expect(api.analytics.deleteView).not.toHaveBeenCalled();
    } finally { window.localStorage.removeItem("eye.admin.language"); }
  });

  it("announces loading and a genuinely empty saved list separately", async () => {
    let finish!: (rows: typeof saved) => void;
    vi.mocked(api.analytics.views).mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    render(<CalculatedMetricsPage />);
    expect(screen.getByRole("status")).toHaveTextContent("Loading saved metrics…");
    expect(screen.queryByText("No saved calculated metrics.")).not.toBeInTheDocument();
    await act(async () => finish([]));
    expect(await screen.findByText("No saved calculated metrics.")).toHaveAttribute("role", "status");
    expect(screen.queryByText("Loading saved metrics…")).not.toBeInTheDocument();
  });

  it("allows retrying a failed saved list without changing the tenant", async () => {
    vi.mocked(api.analytics.views).mockRejectedValueOnce(new Error("network unavailable"));
    const user = userEvent.setup();
    render(<CalculatedMetricsPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load saved metrics.");
    expect(screen.queryByText("No saved calculated metrics.")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry loading saved metrics" }));
    expect(await screen.findByRole("button", { name: "Delete: Purchase rate" })).toBeInTheDocument();
    expect(api.analytics.views).toHaveBeenNthCalledWith(1, "tenant-a");
    expect(api.analytics.views).toHaveBeenNthCalledWith(2, "tenant-a");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("localizes saved-list failure and retry for persisted Persian", async () => {
    window.localStorage.setItem("eye.admin.language", "fa");
    vi.mocked(api.analytics.views).mockRejectedValueOnce(new Error("network unavailable"));
    try {
      render(<LanguageProvider><CalculatedMetricsPage /></LanguageProvider>);
      expect(await screen.findByRole("alert")).toHaveTextContent("بارگذاری شاخص‌های ذخیره‌شده ناموفق بود.");
      expect(screen.getByRole("button", { name: "تلاش دوباره برای بارگذاری شاخص‌ها" })).toBeInTheDocument();
    } finally { window.localStorage.removeItem("eye.admin.language"); }
  });
});
