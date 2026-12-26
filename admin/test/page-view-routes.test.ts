import { describe, expect, it } from "vitest";
import { parsePageViewRoutes } from "@/lib/page-view-routes";

describe("page view routes", () => {
  it("preserves order and rejects invalid or duplicate templates", () => {
    expect(parsePageViewRoutes("/products/:id\n/products/sale")).toEqual(["/products/:id", "/products/sale"]);
    for (const text of ["a/:id", "/a?x=1", "/a/:bad-name", "/a\n/a", "/a/"]) expect(parsePageViewRoutes(text)).toBeNull();
    expect(parsePageViewRoutes("")).toEqual([]);
  });
});
