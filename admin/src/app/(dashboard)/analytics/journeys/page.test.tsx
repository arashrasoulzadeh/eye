import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import JourneyPage from "./page";
import { api } from "@/lib/api";

vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "tenant-a", loading: false }) }));
vi.mock("@/components/TimeRangeContext", () => ({ useTimeRange: () => ({ from: 100, to: 200, hours: "1" }), formatTimeRange: () => "Last hour" }));
vi.mock("@/lib/api", () => ({ api: { analytics: { journeys: vi.fn() } }, ApiError: class extends Error { status = 422; } }));

describe("JourneyPage", () => {
  beforeEach(() => vi.clearAllMocks());

  it("explores an exact branch and returns to the root", async () => {
    vi.mocked(api.analytics.journeys).mockImplementation(async (_tenant, _from, _to, prefix) =>
      prefix.length ? { sessions: 2, ended: 1, other: 0, branches: [{ event_name: "checkout", sessions: 1 }] }
        : { sessions: 3, ended: 0, other: 0, branches: [{ event_name: "view", sessions: 2 }, { event_name: "search", sessions: 1 }] });
    render(<JourneyPage />);
    fireEvent.click(await screen.findByRole("button", { name: /view/ }));
    await screen.findByRole("button", { name: /checkout/ });
    expect(api.analytics.journeys).toHaveBeenLastCalledWith("tenant-a", 100, 200, ["view"], expect.any(AbortSignal));
    fireEvent.click(screen.getByRole("button", { name: "Start of observed session" }));
    await screen.findByRole("button", { name: /search/ });
    expect(api.analytics.journeys).toHaveBeenLastCalledWith("tenant-a", 100, 200, [], expect.any(AbortSignal));
  });

  it("shows a failure instead of presenting it as an empty result", async () => {
    vi.mocked(api.analytics.journeys).mockRejectedValueOnce(new Error("network"));
    render(<JourneyPage />);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Could not load journeys."));
    expect(screen.queryByText("No matching session paths.")).not.toBeInTheDocument();
  });
});
