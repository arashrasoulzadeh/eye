import { expect, test } from "@playwright/test";

test("event filters are searchable, shareable and clearable", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
  await page.route("**/api/proxy/**", async route => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith("/event-options")) {
      return route.fulfill({ json: [{ value: "purchase" }, { value: "page_view" }] });
    }
    if (url.pathname.endsWith("/query")) return route.fulfill({ json: { items: [], total: 0, limit: 10, offset: 0 } });
    return route.fulfill({ json: [] });
  });
  await page.goto("/events?from_ts=100&to_ts=200");
  const event = page.getByRole("combobox", { name: "Event name" });
  await event.fill("purchase");
  await page.getByRole("option", { name: "purchase" }).click();
  await expect(page).toHaveURL(/event_name=purchase/);
  await expect(page).toHaveURL(/from_ts=100/);
  await page.reload();
  await expect(page.getByRole("combobox", { name: "Event name" })).toHaveValue("purchase");
  await page.getByRole("button", { name: "Clear all filters" }).click();
  await expect(page).not.toHaveURL(/event_name=/);
  await page.getByRole("button", { name: "Advanced filters" }).click();
  await expect(page.getByLabel("Search event content")).toBeVisible();
});
