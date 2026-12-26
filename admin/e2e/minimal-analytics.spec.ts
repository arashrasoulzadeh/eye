import { expect, test } from "@playwright/test";

test("analytics keeps configuration in settings and supports searchable events", async ({
  page,
  context,
  baseURL,
}) => {
  await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
  await page.route("**/api/proxy/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/event-options")) {
      return route.fulfill({
        json: [
          { value: "purchase", count: 8 },
          { value: "login", count: 3 },
        ],
      });
    }
    return route.fulfill({ json: [] });
  });
  await page.goto("/analytics");
  await expect(page.getByRole("button", { name: "Report settings" })).toBeVisible();
  await expect(page.getByText("Report event mappings")).toHaveCount(0);
  await page.getByRole("button", { name: "Report settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Report settings" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("tab", { name: "Event mappings" }).click();
  await expect(dialog.getByRole("button", { name: "Save mapping" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Report settings" })).toBeFocused();
  await page.getByRole("button", { name: "Search pages" }).click();
  const search = page.getByRole("dialog", { name: "Search pages" });
  await expect(search).toBeVisible();
  expect(await search.evaluate((el) => !!el.closest("header"))).toBe(false);
  const bounds = await search.locator("..").boundingBox();
  expect(bounds?.width).toBe(await page.evaluate(() => innerWidth));
  await page.keyboard.press("Escape");
});
