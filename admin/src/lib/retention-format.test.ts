import { describe, expect, it } from "vitest";
import { formatRetention } from "./retention-format";

describe("formatRetention", () => {
  it("formats backend retention ratios as percentages", () => {
    expect(formatRetention(1, "en")).toBe("100.0%");
    expect(formatRetention(0.254, "en")).toBe("25.4%");
    expect(formatRetention(0, "en")).toBe("0.0%");
  });
});
