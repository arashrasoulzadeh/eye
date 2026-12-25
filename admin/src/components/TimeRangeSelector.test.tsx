import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it } from "vitest";
import { LanguageProvider } from "./LanguageContext";
import { TimeRangeProvider, TimeRangeSelector } from "./TimeRangeContext";

afterEach(() => {
  cleanup();
  window.localStorage.clear();
});

it("localizes the range selector and supports keyboard dismissal", async () => {
  window.localStorage.setItem("eye.admin.language", "fa");
  render(<LanguageProvider><TimeRangeProvider><TimeRangeSelector /></TimeRangeProvider></LanguageProvider>);
  const user = userEvent.setup();
  const trigger = screen.getByRole("button", { name: "۲۴ ساعت اخیر" });
  await user.click(trigger);
  expect(trigger).toHaveAttribute("aria-expanded", "true");
  expect(screen.getByText("بازه زمانی سراسری")).toBeInTheDocument();
  await user.keyboard("{Escape}");
  expect(trigger).toHaveAttribute("aria-expanded", "false");
  expect(trigger).toHaveFocus();
});
