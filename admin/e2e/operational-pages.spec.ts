import { expect, test } from "@playwright/test";

test.beforeEach(async ({ context, page, baseURL }) => {
  await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
  await page.addInitScript(() => localStorage.setItem("eye.admin.tenant", "tenant"));
});

test("users and recent events request independent pages", async ({ page }) => {
  const requests: URL[] = [];
  await page.route("**/api/proxy/**", async route => {
    const url = new URL(route.request().url()); requests.push(url);
    if (url.pathname.endsWith("/tenants")) return route.fulfill({ json: [{ ID: "tenant", Name: "Tenant" }] });
    if (url.pathname.endsWith("/sessions")) {
      const offset = Number(url.searchParams.get("offset"));
      return route.fulfill({ json: { total: 26, items: [{ ID: "s"+offset, TenantID: "tenant", IP: "1.2.3."+offset, UserAgent: "Chrome", LastSeen: new Date().toISOString(), ProfileSessions: 2, ProfileEvents: 4 }] } });
    }
    if (url.pathname.endsWith("/query")) return route.fulfill({ json: { total: 26, items: [] } });
    return route.fulfill({ json: [] });
  });
  await page.goto("/users");
  const next = page.getByRole("button", { name: "Next", exact: true });
  await expect(next).toHaveCount(2);
  await next.first().click();
  await expect.poll(() => requests.some(u => u.pathname.endsWith("/sessions") && u.searchParams.get("offset") === "25" && u.searchParams.get("profiles") === "true")).toBe(true);
  await next.last().click();
  await expect.poll(() => requests.some(u => u.pathname.endsWith("/query") && u.searchParams.get("offset") === "25")).toBe(true);
});

test("leaderboard exposes settings, standings, analytics and moderation", async ({ page }) => {
  await page.route("**/api/proxy/**", async route => {
    const url = new URL(route.request().url());
    return route.fulfill({ json: url.pathname.endsWith("/tenants") ? [{ ID: "tenant", Name: "Tenant" }] : [] });
  });
  await page.goto("/leaderboards");
  await expect(page.getByRole("tab", { name: "Standings" })).toBeVisible();
  await page.getByRole("tab", { name: "Analytics" }).click();
  await expect(page.getByText("Score distribution")).toBeVisible();
  await page.getByRole("tab", { name: "Settings" }).click();
  await expect(page.getByText("Scoring rule")).toBeVisible();
});
