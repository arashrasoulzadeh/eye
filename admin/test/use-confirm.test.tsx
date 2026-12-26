import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { useConfirm } from "@/components/useConfirm";

afterEach(cleanup);

function Fixture({ action }: { action: () => void }) {
  const { confirm, confirmation } = useConfirm();
  return <section><button onClick={async () => {
    if (await confirm({ title: "Delete item?", description: "This cannot be undone.", confirmLabel: "Delete", danger: true })) action();
  }}>Delete item</button>{confirmation}</section>;
}

it("runs the action only after confirmation and restores focus on cancel", async () => {
  const user = userEvent.setup();
  const action = vi.fn();
  const { container } = render(<Fixture action={action} />);
  const trigger = screen.getByRole("button", { name: "Delete item" });
  await user.click(trigger);
  const dialog = screen.getByRole("dialog", { name: "Delete item?" });
  expect(container).not.toContainElement(dialog);
  expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(trigger).toHaveFocus();
  expect(action).not.toHaveBeenCalled();
  await user.click(trigger);
  await user.click(screen.getByRole("button", { name: "Delete" }));
  expect(action).toHaveBeenCalledOnce();
});
