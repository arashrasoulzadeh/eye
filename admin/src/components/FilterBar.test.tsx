import { render, screen, fireEvent } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { FilterBar } from "./DesignSystem";

it("shows active filters and clears them together", () => {
  const clear = vi.fn();
  render(<FilterBar filters={[{ key: "event", label: "Event", value: "purchase" }]} onClear={clear}
    advanced={<input aria-label="Payload search" />}><input aria-label="Event name" /></FilterBar>);
  expect(screen.getByText("Event: purchase")).toBeInTheDocument();
  expect(screen.queryByLabelText("Payload search")).not.toBeInTheDocument();
  fireEvent.click(screen.getByText("Advanced filters"));
  expect(screen.getByLabelText("Payload search")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Clear all filters" }));
  expect(clear).toHaveBeenCalledOnce();
});
