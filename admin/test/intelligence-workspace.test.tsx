import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import IntelligencePage from "@/app/(dashboard)/intelligence/page";

const mocks = vi.hoisted(() => ({ list: vi.fn(), suggestions: vi.fn(), quality: vi.fn(), alerts: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: { intelligence: { list: mocks.list, suggestions: mocks.suggestions, quality: mocks.quality, alerts: mocks.alerts } } }));
vi.mock("@/components/TenantContext", () => ({
  useTenant: () => ({ tenantId: "tenant", tenants: [{ ID: "tenant", Name: "Tenant" }], loading: false }),
}));
vi.mock("@/components/TimeRangeContext", () => ({ useTimeRange: () => ({ from: 1000, to: 2000 }) }));
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it("loads profiles only when the profiles tab is selected", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => ({ installed: "v1", latest: null }) }));
  mocks.suggestions.mockResolvedValue([]);
  mocks.quality.mockResolvedValue({ coverage_score: 80 });
  mocks.alerts.mockResolvedValue([]);
  mocks.list.mockResolvedValue([{ fingerprint: "fp1", tags: ["buyer"], scores: {}, features: {}, confidence: 0.8 }]);
  const user = userEvent.setup();
  render(<IntelligencePage />);
  expect(screen.getByRole("tab", { name: "Overview" })).toHaveAttribute("aria-selected", "true");
  expect(mocks.list).not.toHaveBeenCalled();
  await user.click(screen.getByRole("tab", { name: "Profiles & labels" }));
  await waitFor(() => expect(mocks.list).toHaveBeenCalledWith("tenant"));
  expect(await screen.findByText("fp1")).toBeInTheDocument();
});
