import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import StreamPage from "@/app/(dashboard)/stream/page";

const mocks = vi.hoisted(() => ({ list: vi.fn(), listPage: vi.fn(), options: vi.fn() }));
vi.mock("@/lib/api", () => ({
  api: { events: { list: mocks.list, listPage: mocks.listPage }, eventOptions: mocks.options },
}));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "tenant", loading: false }) }));
vi.mock("@/components/TimeRangeContext", () => ({
  useTimeRange: () => ({ from: 1000, to: 2000, hours: "1" }),
  formatTimeRange: () => "Last hour",
}));
afterEach(cleanup);

it("uses the events table and pauses live polling", async () => {
  const rows = [{ EventID: "e1", EventName: "purchase", TenantID: "tenant", SessionID: "s1", ClientTS: 1500, Source: "client" }];
  mocks.listPage.mockResolvedValue({ items: rows, total: 26 });
  mocks.list.mockResolvedValue(rows);
  mocks.options.mockResolvedValue([]);
  const user = userEvent.setup();
  render(<StreamPage />);
  await waitFor(() => expect(screen.getByRole("table")).toBeInTheDocument());
  expect(within(screen.getByRole("table")).getByText("purchase")).toBeInTheDocument();
  expect(mocks.listPage).toHaveBeenCalledOnce();
  await user.click(screen.getByRole("button", { name: "Pause" }));
  expect(screen.getByRole("button", { name: "Resume" })).toBeInTheDocument();
  expect(within(screen.getByRole("table")).getByText("purchase")).toBeInTheDocument();
});

it("retries after a failed poll and recovers without losing live controls", async () => {
  mocks.listPage.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({
    items: [{ EventID: "recovered", EventName: "signup", TenantID: "tenant", SessionID: "s1", ClientTS: 1500 }],
    total: 1,
  });
  const user = userEvent.setup();
  render(<StreamPage />);
  expect(await screen.findByRole("alert")).toBeInTheDocument();
  await waitFor(() => expect(within(screen.getByRole("table")).getByText("signup")).toBeInTheDocument(), { timeout: 5000 });
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Pause" }));
  expect(screen.getByRole("button", { name: "Resume" })).toBeInTheDocument();
});

it("keeps older pages stable while live polling is paused", async () => {
  mocks.listPage.mockReset();
  mocks.listPage.mockResolvedValueOnce({ items: [{ EventID: "new", EventName: "new", TenantID: "t1", SessionID: "s1", ClientTS: 1500 }], total: 26 })
    .mockResolvedValueOnce({ items: [{ EventID: "old", EventName: "old", TenantID: "t1", SessionID: "s2", ClientTS: 1200 }], total: 26 });
  const user = userEvent.setup();
  render(<StreamPage />);
  await screen.findByRole("table");
  await user.click(screen.getByRole("button", { name: "Pause" }));
  await user.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() => expect(within(screen.getByRole("table")).getByText("old")).toBeInTheDocument());
  expect(mocks.listPage).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 25, limit: 25 }));
});

it("applies an event insight filter to the live request", async () => {
  mocks.listPage.mockReset();
  mocks.listPage.mockResolvedValue({
    items: [{ EventID: "filter", EventName: "purchase", TenantID: "tenant", SessionID: "s1", ClientTS: 1500 }],
    total: 1,
  });
  const user = userEvent.setup();
  render(<StreamPage />);
  await screen.findByRole("table");
  await user.click(screen.getByText("Event insights"));
  await user.click(screen.getByRole("button", { name: /purchase · 1/ }));
  await waitFor(() => expect(mocks.listPage).toHaveBeenLastCalledWith(
    expect.objectContaining({ event_name: "purchase", offset: 0 }),
  ));
});
