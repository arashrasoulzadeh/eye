import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import GraphsPage from "@/app/(dashboard)/graphs/page";

const mocks = vi.hoisted(() => ({ results: vi.fn(), listPage: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: {
  tenants: { list: async () => [{ ID: "t1", Name: "Tenant" }] },
  questions: { listPage: mocks.listPage, results: mocks.results },
} }));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "t1" }) }));
vi.mock("@/components/TimeRangeContext", () => ({
  useTimeRange: () => ({ from: 1000, to: 2000, hours: "1" }), formatTimeRange: () => "Last hour",
}));
vi.mock("@/components/Chart", () => ({ LineTrend: () => <div>Line result</div>, BarBreakdown: () => <div>Bar result</div> }));
afterEach(cleanup);

it("uses the saved graph settings and lets the user override the time range", async () => {
  mocks.listPage.mockResolvedValue({ total: 1, items: [{ ID: "q1", Name: "Purchases", EventName: "buy", ChartType: "bar", RangeMode: "relative", RelativeDays: 7 }] });
  mocks.results.mockResolvedValue({ points: [] });
  const user = userEvent.setup();
  render(<GraphsPage />);
  await screen.findByText("Purchases");
  await user.click(screen.getByRole("button", { name: "Load graph" }));
  await screen.findByText("Bar result");
  expect(mocks.results).toHaveBeenLastCalledWith("t1", "q1", undefined);
  const ranges = screen.getAllByRole("combobox");
  await user.click(ranges[ranges.length - 1]);
  await user.click(screen.getByRole("option", { name: "Global time range" }));
  expect(screen.queryByText("Bar result")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Load graph" }));
  await waitFor(() => expect(mocks.results).toHaveBeenLastCalledWith("t1", "q1", { from_ts: 1000, to_ts: 2000 }));
});
