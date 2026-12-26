import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { DataTable } from "@/components/DataTable";

afterEach(cleanup);

it("clears a table filter and resets server pagination", async () => {
  const user = userEvent.setup();
  const onQueryChange = vi.fn();
  render(<DataTable columns={[{ key: "name", header: "Name", render: (row: { name: string }) => row.name }]}
    rows={[{ name: "Alpha" }]} rowKey={(row) => row.name} serverSide totalRows={20} onQueryChange={onQueryChange} />);
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.type(screen.getByRole("textbox", { name: "Filter table" }), "Alpha");
  await user.click(screen.getByRole("button", { name: "Clear filter" }));
  expect(screen.getByRole("textbox", { name: "Filter table" })).toHaveValue("");
  expect(onQueryChange).toHaveBeenLastCalledWith(expect.objectContaining({ filter: "", page: 0 }));
});

it("renders row details above the application shell", async () => {
  const user = userEvent.setup();
  const { container } = render(<DataTable columns={[{ key: "name", header: "Name", render: (row: { name: string }) => row.name }]}
    rows={[{ name: "Alpha" }]} rowKey={(row) => row.name} />);
  await user.click(screen.getByRole("button", { name: "Inspect row Alpha" }));
  expect(container).not.toContainElement(screen.getByRole("dialog", { name: "Row details" }));
  await user.keyboard("{Escape}");
  expect(screen.getByRole("button", { name: "Inspect row Alpha" })).toHaveFocus();
});
