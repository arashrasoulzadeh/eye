import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, fireEvent, within } from "@testing-library/react";
import AlertsPage from "./page";
import { ToastProvider } from "@/components/Toast";

vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return {
    ...actual,
    api: {
      tenants: { list: vi.fn() },
      events: { list: vi.fn() },
      alerts: { list: vi.fn(), listPage: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn(), setEnabled: vi.fn(), test: vi.fn() },
    },
  };
});

import { api } from "@/lib/api";

function renderPage() {
  return render(
    <ToastProvider>
      <AlertsPage />
    </ToastProvider>
  );
}

const baseRule = {
  ID: "r1",
  TenantID: "t1",
  EventName: "error",
  DimsKey: "",
  Metric: "count",
  Threshold: 10,
  WindowSeconds: 0,
  WebhookURL: "https://example.com/hook",
  Enabled: true,
  LastFiredAt: 0,
  LastFiredCount: 0,
  CreatedAt: 0,
  UpdatedAt: 0,
};

describe("AlertsPage", () => {
  beforeEach(() => {
    vi.mocked(api.tenants.list).mockResolvedValue([{ ID: "t1", Name: "acme", APIKey: "", CreatedAt: "" }]);
    vi.mocked(api.events.list).mockResolvedValue([]);
    vi.mocked(api.alerts.list).mockResolvedValue([baseRule]);
    vi.mocked(api.alerts.listPage).mockResolvedValue({ items: [baseRule], total: 1, limit: 10, offset: 0 });
  });

  it("lists existing alert rules with enabled status and never-fired state", async () => {
    renderPage();
    await waitFor(() => expect(screen.getByText("error")).toBeInTheDocument());
    expect(screen.getByText("enabled")).toBeInTheDocument();
    expect(screen.getByText("never")).toBeInTheDocument();
  });

  it("toggles a rule's enabled state", async () => {
    vi.mocked(api.alerts.setEnabled).mockResolvedValue({ ...baseRule, Enabled: false });
    renderPage();
    await waitFor(() => expect(screen.getByText("error")).toBeInTheDocument());
    fireEvent.click(screen.getByText("Disable"));
    expect(api.alerts.setEnabled).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Disable" }));
    await waitFor(() => expect(api.alerts.setEnabled).toHaveBeenCalledWith("r1", false));
  });

  it("deletes a rule after confirmation", async () => {
    vi.mocked(api.alerts.remove).mockResolvedValue(undefined);
    renderPage();
    await waitFor(() => expect(screen.getByText("error")).toBeInTheDocument());
    fireEvent.click(screen.getByText("Delete"));
    fireEvent.click(screen.getByText("Delete rule"));
    await waitFor(() => expect(api.alerts.remove).toHaveBeenCalledWith("r1"));
  });

  it("creates a new rule from the form", async () => {
    vi.mocked(api.alerts.create).mockResolvedValue({ ...baseRule, ID: "r2" });
    renderPage();
    await waitFor(() => expect(screen.getByText("error")).toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: "New rule" }));
    fireEvent.change(screen.getByPlaceholderText("error"), { target: { value: "purchase" } });
    fireEvent.change(screen.getByPlaceholderText("https://example.com/hook"), { target: { value: "https://example.com/wh" } });
    fireEvent.click(screen.getByText("Create rule"));

    await waitFor(() =>
      expect(api.alerts.create).toHaveBeenCalledWith({ tenant_id: "t1", event_name: "purchase", metric: "count", threshold: 10, webhook_url: "https://example.com/wh" })
    );
  });

  it("edits an existing rule", async () => {
    vi.mocked(api.alerts.update).mockResolvedValue({ ...baseRule, Threshold: 25 });
    renderPage();
    await waitFor(() => expect(screen.getByText("error")).toBeInTheDocument());
    fireEvent.click(screen.getByText("Edit"));
    fireEvent.change(screen.getByDisplayValue("10"), { target: { value: "25" } });
    fireEvent.click(screen.getByText("Save rule"));
    expect(api.alerts.update).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole("dialog", { name: "Update active alert rule?" })).getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(api.alerts.update).toHaveBeenCalledWith("r1", { event_name: "error", dims_key: "", metric: "count", threshold: 25, webhook_url: "https://example.com/hook", destination: "webhook" }));
  });
});

it("sends the selected conversion metric and window", async () => {
  vi.mocked(api.tenants.list).mockResolvedValue([{ ID: "t1", Name: "acme", APIKey: "", CreatedAt: "" }]);
  vi.mocked(api.events.list).mockResolvedValue([]);
  vi.mocked(api.alerts.listPage).mockResolvedValue({ items: [], total: 0, limit: 10, offset: 0 });
  vi.mocked(api.alerts.create).mockResolvedValue(baseRule);
  renderPage();
  await waitFor(() => expect(screen.getByRole("button", { name: "New rule" })).toBeEnabled());
  fireEvent.click(screen.getByRole("button", { name: "New rule" }));
  await waitFor(() => expect(screen.getByRole("dialog")).toBeInTheDocument());
  fireEvent.change(screen.getByPlaceholderText("error"), { target: { value: "landing,purchase" } });
  const dialog = within(screen.getByRole("dialog"));
  fireEvent.focus(dialog.getAllByRole("combobox").find(el => (el as HTMLInputElement).value === "Count")!);
  fireEvent.click(screen.getByRole("option", { name: "Conversion" }));
  fireEvent.change(screen.getByPlaceholderText("https://example.com/hook"), { target: { value: "https://example.com/wh" } });
  fireEvent.click(screen.getByRole("button", { name: "Create rule" }));
  await waitFor(() => expect(api.alerts.create).toHaveBeenCalledWith(expect.objectContaining({ metric: "conversion", window_seconds: 300 })));
});

it("confirms before sending a test notification", async () => {
  vi.mocked(api.tenants.list).mockResolvedValue([{ID:"t1",Name:"acme",APIKey:"",CreatedAt:""}]);
  vi.mocked(api.events.list).mockResolvedValue([]);
  vi.mocked(api.alerts.listPage).mockResolvedValue({items:[baseRule],total:1,limit:10,offset:0});
  vi.mocked(api.alerts.test).mockResolvedValue(undefined);
  renderPage();
  await screen.findByText("error");
  fireEvent.click(screen.getByRole("button",{name:"Send test"}));
  expect(api.alerts.test).not.toHaveBeenCalled();
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button",{name:"Send test"}));
  await waitFor(() => expect(api.alerts.test).toHaveBeenCalledWith("r1"));
});
