import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Sidebar } from "./Sidebar";
import { CommandPalette } from "./CommandPalette";
import { AdminTopbar } from "./AdminTopbar";
import { LanguageProvider } from "./LanguageContext";

const { push, pathname } = vi.hoisted(() => ({ push: vi.fn(), pathname: { value: "/analytics/funnel" } }));
vi.mock("next/navigation", () => ({
  usePathname: () => pathname.value,
  useRouter: () => ({ push }),
}));

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  push.mockClear();
  pathname.value = "/analytics/funnel";
});

describe("admin navigation", () => {
  it("keeps the active analytics child visible and uniquely selected", async () => {
    render(<Sidebar />);
    const nav = screen.getByRole("navigation", { name: "Navigation" });
    const funnel = within(nav).getByRole("link", { name: "Funnels" });
    expect(funnel).toHaveAttribute("aria-current", "page");
    expect(within(nav).getByRole("link", { name: "Analytics" })).not.toHaveAttribute("aria-current");
    expect(within(nav).getByRole("link", { name: "Calculated metrics" })).toHaveAttribute(
      "href",
      "/analytics/calculated-metrics",
    );
    await userEvent.click(within(nav).getByRole("button", { name: "Operations" }));
    expect(within(nav).getByRole("link", { name: "Dead Letters" })).toHaveAttribute("href", "/dead-letters");
  });

  it("shows a real title for routes that previously fell back to Admin or raw slugs", () => {
    pathname.value = "/leaderboards";
    const { rerender } = render(<AdminTopbar />);
    expect(screen.getByText("Leaderboards")).toBeInTheDocument();
    pathname.value = "/analytics/calculated-metrics";
    rerender(<AdminTopbar />);
    expect(screen.getByText("Calculated metrics")).toBeInTheDocument();
  });

  it("renders the search dialog outside the sticky topbar", async () => {
    const user = userEvent.setup();
    const { container } = render(<AdminTopbar />);
    await user.click(screen.getByRole("button", { name: "Search pages" }));
    const dialog = screen.getByRole("dialog", { name: "Search pages" });
    expect(container.querySelector("header")).not.toContainElement(dialog);
    expect(document.body).toContainElement(dialog);
    expect(within(dialog).getByRole("searchbox")).toHaveFocus();
  });

  it("finds all registered pages, accepts Enter, closes on Escape and restores focus", async () => {
    const user = userEvent.setup();
    render(<CommandPalette />);
    const trigger = screen.getByRole("button", { name: "Search pages" });
    await user.click(trigger);
    const dialog = screen.getByRole("dialog", { name: "Search pages" });
    const input = within(dialog).getByRole("searchbox");
    expect(input).toHaveFocus();
    await user.type(input, "leaderboards");
    await user.keyboard("{Enter}");
    expect(push).toHaveBeenCalledWith("/leaderboards");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
    await user.click(trigger);
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it("matches the localized Persian page label", async () => {
    window.localStorage.setItem("eye.admin.language", "fa");
    render(
      <LanguageProvider>
        <CommandPalette />
      </LanguageProvider>,
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "جست‌وجوی صفحات" }));
    await user.type(screen.getByRole("searchbox"), "رتبه‌بندی");
    await user.keyboard("{Enter}");
    expect(push).toHaveBeenCalledWith("/leaderboards");
  });
});
