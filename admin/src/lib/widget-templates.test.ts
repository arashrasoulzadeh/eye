import { describe, expect, it } from "vitest";
import { widgetTemplates } from "./widget-templates";

describe("widget templates", () => {
  it("provides at least twenty distinct grouped, editable read-only queries", () => {
    expect(widgetTemplates.length).toBeGreaterThanOrEqual(20);
    expect(new Set(widgetTemplates.map(item => item.id)).size).toBe(widgetTemplates.length);
    expect(new Set(widgetTemplates.map(item => item.group)).size).toBeGreaterThanOrEqual(3);
    for (const item of widgetTemplates) {
      expect(item.config.sql).toMatch(/^SELECT\s/i);
      expect(item.config.sql).toMatch(/\bFROM events\b/i);
    }
  });
});
