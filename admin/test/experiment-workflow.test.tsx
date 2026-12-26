import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import ExperimentsPage from "@/app/(dashboard)/experiments/page";

const mocks = vi.hoisted(() => ({ assign: vi.fn(), page: vi.fn() }));
vi.mock("@/lib/api", () => ({
  ApiError: class extends Error {},
  api: {
    tenants: { list: async () => [{ ID: "t", Name: "Tenant" }] },
    operations: { experimentsPage: mocks.page, assignExperiment: mocks.assign },
  },
}));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "t" }) }));
afterEach(cleanup);

it("opens session assignment for the selected experiment", async () => {
  mocks.page.mockResolvedValue({ items: [{ ID: "exp1", TenantID: "t", Name: "Checkout", Variants: "a,b", Traffic: 100, Enabled: true }], total: 1 });
  mocks.assign.mockResolvedValue({ variant: "a" });
  const user = userEvent.setup();
  render(<ExperimentsPage />);
  await screen.findByText("Checkout");
  expect(screen.queryByPlaceholderText("Session ID")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Assign session" }));
  const dialog = screen.getByRole("dialog");
  expect(dialog).toHaveTextContent("Checkout");
  await user.type(within(dialog).getByPlaceholderText("Session ID"), "session1");
  await user.click(within(dialog).getByRole("button", { name: "Assign variant" }));
  expect(mocks.assign).toHaveBeenCalledWith("exp1", "session1");
});
