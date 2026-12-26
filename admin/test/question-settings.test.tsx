import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import QuestionsPage from "@/app/(dashboard)/questions/page";

const mocks = vi.hoisted(() => ({ save: vi.fn(), listPage: vi.fn() }));
vi.mock("@/lib/api", () => ({ api: {
  tenants: { list: async () => [{ ID: "t1", Name: "Tenant" }] },
  eventOptions: async () => [{ value: "buy" }],
  questions: { save: mocks.save, listPage: mocks.listPage },
} }));
vi.mock("@/components/TenantContext", () => ({ useTenant: () => ({ tenantId: "t1" }) }));
afterEach(cleanup);

it("preserves saved graph settings when editing a question", async () => {
  mocks.listPage.mockResolvedValue({ total: 1, items: [{ ID: "q1", Name: "Purchases", EventName: "buy", EventNames: "buy",
    MatchMode: "any", ChartType: "bar", RangeMode: "relative", RelativeDays: 7 }] });
  mocks.save.mockResolvedValue({});
  const user = userEvent.setup();
  render(<QuestionsPage />);
  await user.click(await screen.findByRole("button", { name: "Edit" }));
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(mocks.save).toHaveBeenCalledWith(expect.objectContaining({
    ID: "q1", ChartType: "bar", RangeMode: "relative", RelativeDays: 7,
  })));
});
