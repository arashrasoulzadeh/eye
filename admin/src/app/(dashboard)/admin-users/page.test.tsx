import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { ToastProvider } from "@/components/Toast";
import AdminUsersPage from "./page";
import { api } from "@/lib/api";

vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api: { adminUsers: { listPage: vi.fn(), create: vi.fn(), update: vi.fn(), remove: vi.fn() } } };
});

const user = { id:"u1", email:"a@example.com", name:"A", role:"viewer" as const, status:"active" as const, created_at:1 };
describe("AdminUsersPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.adminUsers.listPage).mockResolvedValue({ items:[user], total:1, limit:10, offset:0 });
  });
  it("keeps invitation fields in a dialog and edits the selected user", async () => {
    vi.mocked(api.adminUsers.update).mockResolvedValue(user);
    render(<ToastProvider><AdminUsersPage /></ToastProvider>);
    await screen.findByText("a@example.com");
    expect(screen.queryByRole("dialog")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name:"Edit" }));
    const dialog = within(screen.getByRole("dialog"));
    expect(dialog.getByDisplayValue("a@example.com")).toBeInTheDocument();
    fireEvent.click(dialog.getByRole("button", { name:"Save user" }));
    await waitFor(() => expect(api.adminUsers.update).toHaveBeenCalledWith("u1", expect.objectContaining({ email:"a@example.com" })));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});
