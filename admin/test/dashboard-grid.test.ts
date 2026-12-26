import { describe, expect, it } from "vitest";
import { arrangeWidgets, placeWidget } from "@/lib/dashboard-grid";
import type { DashboardWidget } from "@/lib/api";

const widgets: DashboardWidget[] = [
  { id: "a", type: "events", size: "small" },
  { id: "b", type: "trend", size: "wide" },
  { id: "c", type: "sessions", size: "small" },
];

describe("dashboard grid", () => {
  it("places legacy widgets without overlap", () => {
    const placed = arrangeWidgets(widgets);
    expect(placed.map(w => [w.gridX, w.gridY, w.rows])).toEqual([[0, 0, 2], [3, 0, 5], [9, 0, 2]]);
  });
  it("moves and resizes a widget while displacing collisions", () => {
    const placed = arrangeWidgets(widgets);
    const moved = placeWidget(placed, "a", { gridX: 3, gridY: 0, columns: 6, rows: 4 });
    expect(moved.find(w => w.id === "a")).toMatchObject({ gridX: 3, gridY: 0, columns: 6, rows: 4 });
    expect(moved.find(w => w.id === "b")?.gridY).toBeGreaterThanOrEqual(4);
    expect(arrangeWidgets(moved)).toEqual(moved);
  });
  it("clamps dimensions and position to the grid", () => {
    const moved = placeWidget(arrangeWidgets(widgets), "a", { gridX: 11, gridY: -2, columns: 8, rows: 100 });
    expect(moved[0]).toMatchObject({ gridX: 4, gridY: 0, columns: 8, rows: 12 });
  });
});
