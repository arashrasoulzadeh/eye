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
  const picker = page.getByRole("dialog", { name: "Add widget" });
  await picker.getByLabel("Search widgets").fill("Custom");
  await picker.getByRole("button", { name: "Custom widget" }).click();
  await picker.getByRole("button", { name: "Add widget" }).click();
  const editor = page.getByRole("dialog", { name: "Edit widget" });
  await editor.getByLabel("Widget title").fill("Purchase breakdown");
  await editor.getByRole("combobox", { name: "Visualization" }).click();
  await editor.getByRole("option", { name: "Table", exact: true }).click();
  await editor.getByLabel("Read-only SQL").fill("SELECT type, COUNT(*) AS total FROM events GROUP BY type");
  await editor.getByRole("combobox", { name: "Widget time range" }).click();
  await editor.getByRole("option", { name: "Fixed time range" }).click();
  await editor.getByLabel("From", { exact: true }).fill("2026-01-01T10:00");
  await editor.getByLabel("To", { exact: true }).fill("2026-01-02T10:00");
  await editor.getByRole("button", { name: "Preview query" }).click();
  await expect(editor.getByText(/2 Rows/)).toBeVisible();
  await expect(editor.getByRole("table")).toBeVisible();
  await editor.getByRole("button", { name: "Apply" }).click();
  const custom = page.locator(".eye-widget-grid-item").filter({ has: page.getByRole("heading", { name: "Purchase breakdown" }) });
  const handle = custom.getByRole("button", { name: "Drag widget" });
  const box = await handle.boundingBox();
  const grid = await page.locator("[data-dashboard-grid]").boundingBox();
  await page.mouse.move(box!.x + box!.width / 2, box!.y + box!.height / 2);
  await page.mouse.down();
  await page.mouse.move(box!.x + box!.width / 2 - (grid!.width + 16) / 2, box!.y + box!.height / 2, { steps: 8 });
  await page.mouse.up();
  await custom.getByRole("button", { name: "Edit" }).click();
  await editor.getByLabel("Width").fill("9");
  await editor.getByRole("button", { name: "Apply" }).click();
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(
    page.getByRole("heading", { name: "Purchase breakdown" }),
  ).toBeVisible();
  await expect(page.getByRole("table")).toBeVisible();
  expect(layout.dashboards[0].widgets.find(w => "title" in w && w.title === "Purchase breakdown")).toMatchObject({
    type: "custom",
    title: "Purchase breakdown",
    columns: 9,
    gridX: 0,
    config: { visualization: "table", timeRange: { from: expect.any(Number), to: expect.any(Number) } },
  });
});
