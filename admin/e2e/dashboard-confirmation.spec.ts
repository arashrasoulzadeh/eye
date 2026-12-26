import { expect, test } from "@playwright/test";

test("dashboard deletion requires confirmation and can be cancelled", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
  let writes = 0;
  let layout = {
    revision: 1,
    dashboards: [
      { id: "overview", name: "Overview", widgets: [] },
      { id: "second", name: "Second", widgets: [] },
    ],
  };
  await page.route("**/api/proxy/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/admin/dashboard-layouts")) {
      if (route.request().method() === "PUT") {
        writes++;
        layout = { ...route.request().postDataJSON(), revision: 2 };
      }
      return route.fulfill({ json: layout });
    }
    return route.fulfill({ json: [] });
  });
  await page.goto("/dashboard");
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Delete this dashboard?" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).not.toBeVisible();
  expect(writes).toBe(0);
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect.poll(() => writes).toBe(1);
  expect(layout.dashboards.map((board) => board.id)).toEqual(["second"]);
});
