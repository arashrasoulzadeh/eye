import { expect, test } from "@playwright/test";

test("drills from smart page paths to exact paths with distinct counts", async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
  await page.addInitScript(() => localStorage.setItem("eye.admin.tenant", "tenant"));
  const requests: Record<string, unknown>[] = [];
  await page.route("**/api/proxy/**", async route => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith("/tenants")) return route.fulfill({ json: [{ ID: "tenant", Name: "Tenant" }] });
    if (url.pathname.endsWith("/query-explorer") && url.searchParams.get("mode") === "dimensions") {
      const body = route.request().postDataJSON() as Record<string, unknown>;
      requests.push(body);
      if (body.page_view_details) {
        return route.fulfill({ json: { rows: body.page_view_parent
          ? [{ group: "/products/123", value: 3, users: 2, sessions: 3 }]
          : [{ group: "/products/:id", value: 5, users: 3, sessions: 4 }] } });
      }
      return route.fulfill({ json: { rows: [], profiles: [], keys: [], types: [] } });
    }
    return route.fulfill({ json: [] });
  });
  await page.goto("/analytics");
  await page.getByRole("button", { name: "/products/:id" }).click();
  await expect(page.getByText("Identified users: 2")).toBeVisible();
  expect(requests.some(r => r.page_view_parent === "/products/:id" && r.group === "@path")).toBe(true);
  await page.getByRole("button", { name: /Back to smart paths/ }).click();
  await expect(page.getByRole("button", { name: "/products/:id" })).toBeVisible();
});
