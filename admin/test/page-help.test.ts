import { expect, it } from "vitest";
import { NAVIGATION_ITEMS } from "@/lib/navigation";
import { pageHelp } from "@/lib/page-help";

it("provides contextual help for every navigation page and its details", () => {
  for (const item of NAVIGATION_ITEMS) {
    expect(pageHelp(item.href), item.href).not.toBe("Use the navigation to explore the admin workspace.");
    expect(pageHelp(item.href + "/example"), item.href).toBeTruthy();
  }
  expect(pageHelp("/events/123")).toBe(pageHelp("/events"));
  expect(pageHelp("/unknown")).toBeTruthy();
});
