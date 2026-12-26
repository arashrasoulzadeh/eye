import { cleanup, render, screen, fireEvent } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { Tabs } from "@/components/DesignSystem";

afterEach(cleanup);

it("supports roving focus and selects tabs with arrow keys", () => {
  const change = vi.fn();
  render(
    <Tabs
      label="Reports"
      value="a"
      onChange={change}
      items={[
        { value: "a", label: "Activity" },
        { value: "b", label: "Retention" },
      ]}
    />,
  );
  const first = screen.getByRole("tab", { name: "Activity" });
  expect(first).toHaveAttribute("aria-selected", "true");
  fireEvent.keyDown(first, { key: "ArrowRight" });
  expect(change).toHaveBeenCalledWith("b");
  expect(screen.getByRole("tab", { name: "Retention" })).toHaveFocus();
});
