import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import QueryPage from "@/app/(dashboard)/query/page";

vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "t1", loading: false }) }));
vi.mock("@/components/TimeRangeContext", () => ({ useTimeRange: () => ({ from: 1000, to: 2000 }) }));
afterEach(cleanup);

it("closes examples after inserting a query", async () => {
  const user = userEvent.setup();
  render(<QueryPage />);
  const summary = screen.getByText("Smart query examples");
  const details = summary.closest("details")!;
  expect(details.open).toBe(false);
  await user.click(summary);
  await user.click(screen.getByRole("button", { name: "Event counts" }));
  expect(details.open).toBe(false);
  expect((screen.getByLabelText("Query Explorer") as HTMLTextAreaElement).value).toContain("COUNT(*)");
});
