import { cleanup, render, screen, fireEvent } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import RetentionPage from "@/app/(dashboard)/analytics/retention/page";

const retention = vi.hoisted(() => vi.fn());
vi.mock("@/lib/api", () => ({ api: { analytics: { retention }, tenants: { list: async () => [] } } }));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "a", tenants: [{ ID: "a", Name: "A" }], setTenantId: vi.fn(), loading: false }) }));
vi.mock("@/components/TimeRangeContext", () => ({ useTimeRange: () => ({ from: 1, to: 100 }) }));
afterEach(cleanup);

it("clears the error after a successful refresh", async () => {
  retention.mockRejectedValueOnce(new Error("offline")).mockResolvedValue([{ cohort_period: "2026-01-01", cohort_size: 2, active_by_n: [2], retained_pct: [100] }]);
  render(<RetentionPage />);
  expect(await screen.findByText("offline")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  expect(await screen.findByText("2026-01-01")).toBeInTheDocument();
  expect(screen.queryByText("offline")).not.toBeInTheDocument();
});
