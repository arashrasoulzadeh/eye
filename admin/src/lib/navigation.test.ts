import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, it } from "vitest";
import { NAVIGATION_ITEMS, navigationItemForPath } from "./navigation";

function pages(directory: string, prefix = ""): string[] {
  return readdirSync(directory, { withFileTypes: true }).flatMap(entry => {
    if (entry.isDirectory()) {
      if (entry.name.startsWith("[")) return [];
      return pages(join(directory, entry.name), prefix + "/" + entry.name);
    }
    return entry.name === "page.tsx" && !/\bredirect\(["']\/intelligence(?:[?"'])/.test(readFileSync(join(directory, entry.name), "utf8")) ? [prefix] : [];
  });
}

it("registers every static, non-redirect admin page exactly once", () => {
  const routes = NAVIGATION_ITEMS.map(item => item.href);
  expect(new Set(routes).size).toBe(routes.length);
  expect([...routes].sort()).toEqual(pages(join(process.cwd(), "src/app/(dashboard)")).sort());
});

it("selects the most specific route and respects path boundaries", () => {
  expect(navigationItemForPath("/analytics/funnel")?.href).toBe("/analytics/funnel");
  expect(navigationItemForPath("/tenants/example")?.href).toBe("/tenants");
  expect(navigationItemForPath("/tenantsettings")).toBeUndefined();
});
