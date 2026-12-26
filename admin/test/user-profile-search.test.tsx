import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import UsersPage from "@/app/(dashboard)/users/page";

const mocks = vi.hoisted(() => ({ sessions: vi.fn(), events: vi.fn() }));
vi.mock("@/lib/api", () => ({ ApiError: class extends Error {}, api: {
  tenants: { list: async () => [{ ID: "t1", Name: "Tenant" }] },
  sessions: { list: mocks.sessions }, events: { listPage: mocks.events },
} }));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "t1", loading: false, setTenantId: vi.fn() }) }));
vi.mock("@/components/TimeRangeContext", () => ({ useTimeRange: () => ({ from: 1000, to: 2000 }) }));
vi.mock("@/components/Chart", () => ({ LineTrend: () => null, BarBreakdown: () => null }));
afterEach(cleanup);

it("searches profiles on the server and resets the page", async () => {
  mocks.sessions.mockResolvedValue({ items: [], total: 0 });
  mocks.events.mockResolvedValue({ items: [], total: 0 });
  const user = userEvent.setup();
  render(<UsersPage />);
  await user.type(await screen.findByRole("searchbox", { name: "Search user profiles" }), "Chrome");
  await waitFor(() => expect(mocks.sessions).toHaveBeenLastCalledWith(expect.objectContaining({
    profiles: true, tenant_id: "t1", filter: "Chrome", offset: 0,
  })));
});
