import { it, expect, vi } from "vitest";
import { render, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { ToastProvider } from "@/components/Toast";
import AdminTeamsPage from "./page";
import { api } from "@/lib/api";

vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api");
  return { ...actual, api: {
    adminTeams:{ listPage:vi.fn(), members:vi.fn(), create:vi.fn(), update:vi.fn(), delete:vi.fn(), addMember:vi.fn(), removeMember:vi.fn() },
    adminUsers:{ list:vi.fn() },
  } };
});
it("renames a selected team in a dialog without creating another team", async () => {
  const team = { id:"t1", name:"Growth", created_at:1, updated_at:1 };
  vi.mocked(api.adminTeams.listPage).mockResolvedValue({items:[team], total:1, limit:10, offset:0});
  vi.mocked(api.adminTeams.members).mockResolvedValue([]);
  vi.mocked(api.adminUsers.list).mockResolvedValue([]);
  vi.mocked(api.adminTeams.update).mockResolvedValue({...team,name:"Product"});
  render(<ToastProvider><AdminTeamsPage /></ToastProvider>);
  await screen.findByRole("button", {name:"Rename"});
  fireEvent.click(screen.getByRole("button", {name:"Rename"}));
  const dialog = within(screen.getByRole("dialog"));
  fireEvent.change(dialog.getByDisplayValue("Growth"), {target:{value:"Product"}});
  fireEvent.click(dialog.getByRole("button", {name:"Save changes"}));
  await waitFor(() => expect(api.adminTeams.update).toHaveBeenCalledWith("t1","Product"));
  expect(api.adminTeams.create).not.toHaveBeenCalled();
});
