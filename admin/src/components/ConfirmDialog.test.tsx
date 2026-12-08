import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ConfirmDialog } from "./ConfirmDialog";
import { LanguageProvider } from "./LanguageContext";
import { useState } from "react";

describe("ConfirmDialog", () => {
  it("renders nothing when closed", () => {
    render(<ConfirmDialog open={false} title="Delete tenant?" onConfirm={vi.fn()} onCancel={vi.fn()} />);
    expect(screen.queryByText("Delete tenant?")).not.toBeInTheDocument();
  });

  it("shows title/description and calls onConfirm / onCancel", async () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    render(
      <ConfirmDialog
        open
        title="Delete tenant?"
        description="This cannot be undone."
        confirmLabel="Delete"
        danger
        onConfirm={onConfirm}
        onCancel={onCancel}
      />
    );
    expect(screen.getByText("Delete tenant?")).toBeInTheDocument();
    expect(screen.getByText("This cannot be undone.")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);

    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});

describe("confirmation accessibility", () => {
  it("labels the modal, focuses the safe action, wraps Tab and restores trigger focus on Escape", async () => {
    const user = userEvent.setup();
    const confirm = vi.fn();
    function Fixture() {
      const [open, setOpen] = useState(false);
      return <><button onClick={()=>setOpen(true)}>Open confirmation</button>
        <ConfirmDialog open={open} title="Delete tenant?" description="This cannot be undone."
          danger confirmLabel="Delete" onConfirm={confirm} onCancel={()=>setOpen(false)} />
        <button>Outside</button></>;
    }
    render(<Fixture />);
    const trigger = screen.getByRole("button",{name:"Open confirmation"});
    await user.click(trigger);
    const dialog = screen.getByRole("dialog",{name:"Delete tenant?"});
    expect(dialog).toHaveAccessibleDescription("This cannot be undone.");
    expect(dialog).toHaveAttribute("aria-modal","true");
    const cancel=screen.getByRole("button",{name:"Cancel"});
    const remove=screen.getByRole("button",{name:"Delete"});
    expect(cancel).toHaveFocus();
    await user.tab({shift:true});
    expect(remove).toHaveFocus();
    await user.tab();
    expect(cancel).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
    expect(confirm).not.toHaveBeenCalled();
  });

  it("renders localized action labels when Persian is selected", () => {
    window.localStorage.setItem("eye.admin.language","fa");
    try {
      render(<LanguageProvider><ConfirmDialog open title="Fixture" onConfirm={vi.fn()} onCancel={vi.fn()} /></LanguageProvider>);
      expect(screen.getByRole("button",{name:"لغو"})).toHaveFocus();
      expect(screen.getByRole("button",{name:"تأیید"})).toBeInTheDocument();
    } finally { window.localStorage.removeItem("eye.admin.language"); }
  });
});
