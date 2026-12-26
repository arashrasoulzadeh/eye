import { expect, test } from "@playwright/test";

test("custom dashboard widgets can be configured, dragged and saved", async ({
  page,
  context,
  baseURL,
}) => {
  await context.addCookies([
    { name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! },
  ]);
  let layout = {
    revision: 1,
    dashboards: [
      {
        id: "board",
        name: "Board",
        widgets: [
          { id: "events", type: "events", size: "small" },
          { id: "sessions", type: "sessions", size: "small" },
        ],
      },
    ],
  };
  await page.route("**/api/proxy/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/admin/dashboard-layouts")) {
      if (route.request().method() === "PUT") {
        layout = { ...route.request().postDataJSON(), revision: 2 };
      }
      return route.fulfill({ json: layout });
    }
    if (path.endsWith("/query-explorer"))
      return route.fulfill({
        json: {
          columns: ["type", "total"],
          rows: [
            ["purchase", 12],
            ["login", 5],
          ],
          truncated: false,
        },
      });
    if (path.endsWith("/dashboard-cache"))
      return route.fulfill({
        json: {
          events: 17,
          sessions: 8,
          tenants: 1,
          cached_at: Date.now(),
          events_by_hour: [],
          events_by_tenant: [],
        },
      });
    if (path.endsWith("/tenants"))
      return route.fulfill({ json: [{ ID: "tenant", Name: "Tenant" }] });
    return route.fulfill({ json: [] });
  });
  await page.addInitScript(() =>
    localStorage.setItem("eye.admin.tenant", "tenant"),
  );
  await page.goto("/dashboard");
  await page.getByRole("button", { name: "Edit dashboard" }).click();
  await page.getByRole("button", { name: "Add widget" }).click();
  await page.getByRole("button", { name: "Custom widget" }).click();
  const custom = page.locator(".eye-widget-grid-item").last();
  await custom.getByLabel("Widget title").fill("Purchase breakdown");
  await custom.getByLabel("Visualization").selectOption("table");
  await custom
    .getByLabel("Read-only SQL")
    .fill("SELECT type, COUNT(*) AS total FROM events GROUP BY type");
  await custom.getByRole("button", { name: "Preview query" }).click();
  await expect(custom.getByText(/2 Rows/)).toBeVisible();
  await custom.getByLabel("Width").selectOption("9");
  await custom
    .getByRole("button", { name: "Drag widget" })
    .dragTo(page.locator(".eye-widget-grid-item").first());
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(
    page.getByRole("heading", { name: "Purchase breakdown" }),
  ).toBeVisible();
  await expect(page.getByRole("table")).toBeVisible();
  expect(layout.dashboards[0].widgets[0]).toMatchObject({
    type: "custom",
    title: "Purchase breakdown",
    columns: 9,
    config: { visualization: "table" },
  });
});
