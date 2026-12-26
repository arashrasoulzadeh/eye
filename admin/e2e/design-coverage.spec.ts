import { expect, test } from "@playwright/test";
import { NAVIGATION_ITEMS } from "../src/lib/navigation";

test.describe.configure({ mode: "parallel" });

const viewports = [
  { name: "mobile", width: 390, height: 844 },
  { name: "tablet", width: 768, height: 1024 },
  { name: "desktop", width: 1440, height: 900 },
] as const;
const fixtures = viewports.flatMap(({ name, width, height }) =>
  (["en", "fa"] as const).flatMap((language) =>
    (["light", "dark"] as const).map((scheme) => ({
      name: `${name} ${language} ${scheme}`,
      viewport: { width, height },
      language,
      scheme,
    })),
  ),
);
for (const fixture of fixtures) {
  test(`shared page hierarchy and layout — ${fixture.name}`, async ({ page, context, baseURL }) => {
    test.setTimeout(240_000);
    await page.setViewportSize(fixture.viewport);
    await page.emulateMedia({ colorScheme: fixture.scheme });
    await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
    await page.addInitScript(
      (language) => localStorage.setItem("eye.admin.language", language),
      fixture.language,
    );
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    for (const item of NAVIGATION_ITEMS) {
      await test.step(item.href, async () => {
        await page.goto(item.href);
        await expect(page.locator(".admin-content h1")).toHaveCount(1, { timeout: 15_000 });
        await expect(page.locator("html")).toHaveAttribute("dir", fixture.language === "fa" ? "rtl" : "ltr");
        expect
          .soft(
            await page.evaluate(() => document.documentElement.scrollWidth - innerWidth),
            `Horizontal overflow on ${item.href}`,
          )
          .toBeLessThanOrEqual(1);
      });
    }
    expect(errors).toEqual([]);
  });
}
