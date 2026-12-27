import { describe, expect, it } from "vitest";
import { readSchemaCompatibility } from "./schema-compatibility";

describe("schema compatibility preview", () => {
  it("accepts supported results and rejects malformed responses", () => {
    expect(readSchemaCompatibility({ compatible: true })).toEqual({ compatible: true });
    expect(readSchemaCompatibility({ compatible: false, reason: "required_added", path: "/id" }))
      .toEqual({ compatible: false, reason: "required_added", path: "/id" });
    for (const value of [null, {}, { compatible: "yes" }, { compatible: false }, { compatible: false, reason: "unknown", path: "/id" }])
      expect(readSchemaCompatibility(value)).toBeNull();
  });
});
