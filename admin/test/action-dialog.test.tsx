import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useState } from "react";
import { ActionDialog } from "@/components/ActionDialog";

function Example() {
  const [open, setOpen] = useState(false);
  return <ActionDialog title="New tenant" open={open} onOpenChange={setOpen}><input aria-label="Name" /></ActionDialog>;
}

describe("ActionDialog", () => {
  it("keeps the form hidden until requested and closes with Escape", () => {
    render(<Example />);
    expect(screen.queryByRole("textbox")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "New tenant" }));
    expect(screen.getByRole("dialog")).toBeTruthy();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
