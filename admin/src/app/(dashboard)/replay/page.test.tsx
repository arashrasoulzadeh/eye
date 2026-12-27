import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import ReplayPage from "./page";
import { api } from "@/lib/api";
import { REPLAY_RECOVERY_KEY } from "@/lib/replay-recovery";

vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api: { tenants: { list: vi.fn() }, operations: { replay: vi.fn() } } };
});
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "t1" }) }));
vi.mock("@/components/TimeRangeContext", () => ({
  useTimeRange: () => ({ from: 100, to: 200, hours: 24 }),
  formatTimeRange: () => "Last 24 hours",
}));
const operation = { tenant: "t1", from: 100, to: 200, id: "0123456789abcdef0123456789abcdef", status: "uncertain" };

beforeEach(() => {
  window.sessionStorage.clear();
  vi.clearAllMocks();
  vi.mocked(api.tenants.list).mockResolvedValue([{ ID: "t1", Name: "Tenant", CreatedAt: "" }]);
});
afterEach(() => window.sessionStorage.clear());

describe("replay recovery", () => {
  it("retries the frozen operation after a reload and clears it only on confirmation", async () => {
    window.sessionStorage.setItem(REPLAY_RECOVERY_KEY, JSON.stringify(operation));
    vi.mocked(api.operations.replay).mockResolvedValue({ operation_id: operation.id, replayed: 2, rejected: 0 });
    render(<ReplayPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Retry same operation" }));
    await waitFor(() => expect(api.operations.replay).toHaveBeenCalledWith("t1", 100, 200, operation.id));
    await waitFor(() => expect(window.sessionStorage.getItem(REPLAY_RECOVERY_KEY)).toBeNull());
  });
  it("blocks retries when an old server does not confirm the operation identity", async () => {
    window.sessionStorage.setItem(REPLAY_RECOVERY_KEY, JSON.stringify(operation));
    vi.mocked(api.operations.replay).mockResolvedValue({ operation_id: "", replayed: 2, rejected: 0 });
    render(<ReplayPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Retry same operation" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Retry same operation" })).toBeDisabled());
    expect(JSON.parse(window.sessionStorage.getItem(REPLAY_RECOVERY_KEY)!).status).toBe("unconfirmed");
    expect(screen.getByRole("button", { name: "Replay events" })).toBeDisabled();
  });
  it("requires confirmation before discarding an uncertain operation", async () => {
    window.sessionStorage.setItem(REPLAY_RECOVERY_KEY, JSON.stringify(operation));
    render(<ReplayPage />);
    fireEvent.click(await screen.findByRole("button", { name: "Discard operation" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(window.sessionStorage.getItem(REPLAY_RECOVERY_KEY)).toBeNull());
    expect(api.operations.replay).not.toHaveBeenCalled();
  });
});
