import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import HealthPage from "@/app/(dashboard)/health/page";

const mocks = vi.hoisted(() => ({
  slo: vi.fn(),
  anomalies: vi.fn(),
  deadLetters: vi.fn(),
  alerts: vi.fn(),
}));
vi.mock("@/lib/api", () => ({
  api: { slo: mocks.slo, operations: { anomalies: mocks.anomalies, deadLetters: mocks.deadLetters }, alerts: { list: mocks.alerts } },
}));
afterEach(cleanup);

it("keeps successful health summaries visible when one service fails", async () => {
  mocks.slo.mockResolvedValue({ availability: 0.999, error_budget_remaining: 0.5, within_slo: true });
  mocks.anomalies.mockRejectedValue(new Error("Unavailable"));
  mocks.deadLetters.mockResolvedValue({ total: 7 });
  mocks.alerts.mockResolvedValue([]);
  render(<HealthPage />);
  await waitFor(() => expect(screen.getByText("99.90%")).toBeInTheDocument());
  expect(screen.getByRole("alert")).toHaveTextContent("Anomalies unavailable");
  expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
});
