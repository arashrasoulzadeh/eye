import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { expect, it } from "vitest";

const root = join(process.cwd(), "src/app");
function pages(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    return entry.isDirectory() ? pages(path) : entry.name === "page.tsx" ? [path] : [];
  });
}

it("uses the shared page hierarchy or an explicit redirect on every UI route", () => {
  const missing = pages(root).filter((path) => {
    const source = readFileSync(path, "utf8");
    if (/redirect\(["']\//.test(source) && !/Page(?:Header|Title)/.test(source)) return false;
    if (/Page(?:Header|Title)/.test(source)) return false;
    const client = source.match(/from ["'](\.\/[^"']+Client)["']/)?.[1];
    return !client || !/Page(?:Header|Title)/.test(readFileSync(join(path, "..", client + ".tsx"), "utf8"));
  });
  expect(missing.map((path) => relative(root, path))).toEqual([]);
});
