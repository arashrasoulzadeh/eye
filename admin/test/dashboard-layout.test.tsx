import { cleanup, render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import Dashboard from "@/app/(dashboard)/dashboard/page";
import { api } from "@/lib/api";

vi.mock("@/components/TenantContext", () => ({
  useTenant: () => ({ tenantId: "", tenants: [], loading: false }),
}));
vi.mock("@/components/TimeRangeContext", async (original) => ({
  ...(await original<typeof import("@/components/TimeRangeContext")>()),
  useTimeRange: () => ({ from: 100, to: 200, hours: "24" }),
}));
vi.mock("@/components/Chart", () => ({ LineTrend: () => null, BarBreakdown: () => null }));
vi.mock("@/lib/api", () => ({
  api: {
    dashboardLayouts: {
      get: vi.fn().mockResolvedValue({ revision: 0, dashboards: [] }),
      save: vi.fn(async (value) => ({ ...value, revision: value.revision + 1 })),
    },
    dashboardCache: vi
      .fn()
      .mockResolvedValue({
        events: 125,
        sessions: 30,
        tenants: 1,
        events_by_hour: [],
        events_by_tenant: [],
        cached_at: 200,
      }),
    eventOptions: vi.fn().mockResolvedValue([]),
    analytics: { pinnedFunnel: vi.fn().mockResolvedValue(null) },
  },
}));
afterEach(cleanup);

it("creates a dashboard and edits its widgets without losing the overview", async () => {
  render(<Dashboard />);
  await screen.findByText("125");
  fireEvent.click(screen.getByRole("button", { name: "New dashboard" }));
  fireEvent.change(screen.getByLabelText("Dashboard name"), { target: { value: "Growth" } });
  fireEvent.click(screen.getByRole("button", { name: "Create dashboard" }));
  await waitFor(() => expect(api.dashboardLayouts.save).toHaveBeenCalled());
  fireEvent.click(screen.getByRole("button", { name: "Edit dashboard" }));
  fireEvent.click(screen.getByRole("button", { name: "Add widget" }));
  fireEvent.click(screen.getByRole("button", { name: "Events" }));
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Add widget" }));
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() =>
    expect(vi.mocked(api.dashboardLayouts.save).mock.calls.at(-1)?.[0].dashboards).toHaveLength(2),
  );
  await waitFor(() => expect(screen.getByRole("button", { name: "Edit dashboard" })).toBeEnabled());
  expect(screen.getByRole("heading", { name: "Events" })).toBeInTheDocument();
}, 15000);

it("reorders and renames widgets in a draft and discards cancelled edits", async () => {
  render(<Dashboard />);
  await screen.findByText("125");
  fireEvent.click(screen.getByRole("button", { name: "Edit dashboard" }));
  fireEvent.click(screen.getAllByRole("button", { name: "Edit" })[0]);
  const title = screen.getByLabelText("Widget title");
  fireEvent.change(title, { target: { value: "Ingest volume" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  fireEvent.keyDown(screen.getAllByRole("button", { name: "Drag widget" })[0], { key: "ArrowDown" });
  expect(screen.getByRole("heading", { name: "Ingest volume" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(screen.queryByRole("heading", { name: "Ingest volume" })).not.toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "Events" })).toBeInTheDocument();
});

it("loads only the data used by the selected dashboard", async () => {
  vi.mocked(api.dashboardLayouts.get).mockResolvedValueOnce({
    revision: 3,
    dashboards: [
      { id: "events", name: "Events only", widgets: [{ id: "w", type: "top_events", size: "wide" }] },
      { id: "empty", name: "Empty", widgets: [] },
    ],
  });
  vi.mocked(api.dashboardCache).mockClear();
  render(<Dashboard />);
  const dashboard = await screen.findByRole("combobox", { name: "Dashboard" });
  await waitFor(() => expect(dashboard).toBeEnabled());
  fireEvent.focus(dashboard);
  await screen.findByRole("option", { name: "Events only" });
  expect(api.dashboardCache).not.toHaveBeenCalled();
  expect(screen.getByRole("heading", { name: "Top events by volume" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("option", { name: "Empty" }));
  expect(screen.getByText("This dashboard has no widgets yet.")).toBeInTheDocument();
  expect(window.location.search).toContain("dashboard=empty");
});
