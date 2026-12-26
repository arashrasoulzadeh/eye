import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import StreamPage from "@/app/(dashboard)/stream/page";

const mocks = vi.hoisted(() => ({ list: vi.fn(), options: vi.fn() }));
vi.mock("@/lib/api", () => ({
  api: { events: { list: mocks.list }, eventOptions: mocks.options },
}));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "tenant", loading: false }) }));
vi.mock("@/components/TimeRangeContext", () => ({
  useTimeRange: () => ({ from: 1000, to: 2000, hours: "1" }),
  formatTimeRange: () => "Last hour",
}));
afterEach(cleanup);

it("uses the events table and pauses live polling", async () => {
  mocks.list.mockResolvedValue([{ EventID: "e1", EventName: "purchase", TenantID: "tenant", SessionID: "s1", ClientTS: 1500, Source: "client" }]);
  mocks.options.mockResolvedValue([]);
  const user = userEvent.setup();
  render(<StreamPage />);
  await waitFor(() => expect(screen.getByRole("table")).toBeInTheDocument());
  expect(screen.getByText("purchase")).toBeInTheDocument();
  expect(mocks.list).toHaveBeenCalledOnce();
  await user.click(screen.getByRole("button", { name: "Pause" }));
  expect(screen.getByRole("button", { name: "Resume" })).toBeInTheDocument();
  expect(screen.getByText("purchase")).toBeInTheDocument();
});
