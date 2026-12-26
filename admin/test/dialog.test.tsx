import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { Dialog } from "@/components/DesignSystem";

afterEach(cleanup);

it("traps focus, dismisses on Escape and restores the trigger", async () => {
  const close = vi.fn();
  const user = userEvent.setup();
  const { rerender } = render(<button>Settings</button>);
  const trigger = screen.getByRole("button", { name: "Settings" });
  trigger.focus();
  rerender(
    <>
      <button>Settings</button>
      <Dialog title="Report settings" onClose={close}>
        <button>Save</button>
      </Dialog>
    </>,
  );
  expect(screen.getByRole("dialog", { name: "Report settings" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Close" })).toHaveFocus();
  await user.keyboard("{Shift>}{Tab}{/Shift}");
  expect(screen.getByRole("button", { name: "Save" })).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(close).toHaveBeenCalledOnce();
  rerender(<button>Settings</button>);
  expect(trigger).toHaveFocus();
});
