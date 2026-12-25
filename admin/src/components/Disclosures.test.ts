import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, it } from "vitest";

it("does not hide all native disclosure controls in the admin content", () => {
  const css = readFileSync(resolve("src/app/globals.css"), "utf8");
  expect(css).not.toMatch(/\.admin-content\s+details\s*\{[^}]*display\s*:\s*none/);
});
