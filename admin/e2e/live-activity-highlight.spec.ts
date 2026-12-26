import { expect, test } from "@playwright/test";

test("highlights only new live activity, then restores the row color", async ({ page, context, baseURL }) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await context.addCookies([{ name: "admin_key", value: "dev-admin-key-1234567890", url: baseURL! }]);
  let polls = 0;
  const event = (id: string) => ({
    EventID: id, EventName: id, SessionID: "session", TenantID: "tenant",
    Source: "client", IngestTS: Date.now(), ClientTS: Date.now(),
  });
  await page.route("**/api/proxy/**", async route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/query")) {
      polls++;
      return route.fulfill({ json: polls === 1 ? [event("old")] : [event("new"), event("old")] });
    }
    return route.fulfill({ json: [] });
  });
  await page.goto("/stream");
  const old = page.getByRole("row").filter({ hasText: "old" });
  const incoming = page.getByRole("row").filter({ hasText: "new" });
  await expect(old).toBeVisible();
  await expect(old).not.toHaveClass(/eye-row-new/);
  await expect(incoming).toHaveClass(/eye-row-new/, { timeout: 10000 });
  await expect(old).not.toHaveClass(/eye-row-new/);
  await expect(incoming).not.toHaveClass(/eye-row-new/, { timeout: 6000 });
});
