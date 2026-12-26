import { expect, test } from "@playwright/test";
import { defaultDashboard } from "../src/lib/dashboard-layout";

const fixtures = [
  { name: "desktop", viewport: { width: 1440, height: 1000 }, colorScheme: "light", language: "en" },
  { name: "mobile", viewport: { width: 390, height: 844 }, colorScheme: "light", language: "en" },
  { name: "Persian RTL dark", viewport: { width: 1440, height: 1000 }, colorScheme: "dark", language: "fa" },
] as const;

for (const fixture of fixtures) {
  test(`dashboard navigation and editing — ${fixture.name}`, async ({ page, context, baseURL }) => {
    await page.setViewportSize(fixture.viewport);
    await page.emulateMedia({ colorScheme: fixture.colorScheme });
    await context.addCookies([{ name: "admin_key", value: "mock-ui-fixture", url: baseURL! }]);
    await page.addInitScript(
      (language) => window.localStorage.setItem("eye.admin.language", language),
      fixture.language,
    );
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    await page.route("**/api/proxy/**", (route) => {
      const url = new URL(route.request().url());
      const path = url.pathname.split("/api/proxy/")[1];
      if (path === "tenants") return route.fulfill({ json: [] });
      if (path === "admin/dashboard-layouts")
        return route.fulfill({ json: { revision: 0, dashboards: [defaultDashboard()] } });
      if (path === "dashboard-cache")
        return route.fulfill({
          json: {
            events: 12845,
            sessions: 2631,
            tenants: 0,
            cached_at: Date.now(),
            events_by_hour: [
              { label: "08:00", value: 240 },
              { label: "09:00", value: 900 },
            ],
            events_by_tenant: [],
          },
        });
      if (path === "event-options")
        return route.fulfill({ json: [{ value: "page_view", count: 100, last_ts: Date.now() }] });
      return route.fulfill({ json: [] });
    });

    await page.goto("/dashboard");
    const fa = fixture.language === "fa";
    await expect(page.getByText(fa ? "۱۲٬۸۴۵" : "12,845", { exact: true })).toBeVisible();
    await expect(page.locator("html")).toHaveAttribute("dir", fa ? "rtl" : "ltr");
    await expect(page.locator("html")).not.toHaveAttribute("data-eye-language-pending", "true");
    await page.getByRole("button", { name: fa ? "ویرایش داشبورد" : "Edit dashboard" }).click();
    await expect(page.getByRole("button", { name: fa ? "ذخیره تغییرات" : "Save changes" })).toBeVisible();
    await page.getByRole("button", { name: fa ? "لغو" : "Cancel", exact: true }).click();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(
      1,
    );

    if (fixture.name === "mobile") {
      const nav = page.getByRole("button", { name: "Navigation", exact: true });
      await nav.click();
      await page.getByRole("button", { name: "Analysis", exact: true }).click();
      await expect(page.getByRole("link", { name: "Funnels", exact: true })).toBeVisible();
      await nav.click();
    }
    const search = page.getByRole("button", { name: fa ? "جست‌وجوی صفحات" : "Search pages", exact: true });
    await search.click();
    await page.getByRole("searchbox").fill(fa ? "رتبه‌بندی" : "leaderboards");
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(search).toBeFocused();
    expect(errors).toEqual([]);
  });
}
