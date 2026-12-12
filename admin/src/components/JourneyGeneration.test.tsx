import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { JourneyGeneration } from "./JourneyGeneration";
import { LanguageProvider } from "./LanguageContext";

describe("JourneyGeneration", () => {
  beforeEach(() => { window.localStorage.clear(); });
  afterEach(() => { vi.unstubAllGlobals(); window.localStorage.clear(); });
  it("generates only after explicit submission using synthetic inputs", async () => {
    const fetcher = vi.fn().mockResolvedValue({ ok: true, json: async () => ({
      version: "fixture-gru", events: [{ event: "engagement", probability: .75 }], gap_bucket: 1, seed: 42,
    }) });
    vi.stubGlobal("fetch", fetcher);
    render(<JourneyGeneration />);
    expect(fetcher).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Synthetic starting events (comma separated)"), { target: { value: "navigation, other" } });
    fireEvent.click(screen.getByRole("button", { name: "Generate journey" }));
    expect(await screen.findByText("engagement")).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledWith("/api/proxy/intelligence/users?action=generate", expect.objectContaining({
      method: "POST", body: JSON.stringify({ events: ["navigation", "other"], steps: 4, gap_bucket: 1, seed: 42 }),
    }));
  });
  it("reports unavailable model without fabricating a continuation", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 503 }));
    render(<JourneyGeneration />);
    fireEvent.click(screen.getByRole("button", { name: "Generate journey" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Installed GRU is unavailable.");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });
  it("localizes on the first render", () => {
    window.localStorage.setItem("eye.admin.language", "fa");
    render(<LanguageProvider><JourneyGeneration /></LanguageProvider>);
    expect(screen.getByRole("button", { name: "تولید مسیر" })).toBeInTheDocument();
  });
});
