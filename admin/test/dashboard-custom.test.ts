import { expect, it } from "vitest";
import { moveWidgetTo } from "@/lib/dashboard-layout";
import type { DashboardWidget } from "@/lib/api";

it("moves a widget to a target position without mutating the layout", () => {
  const widgets: DashboardWidget[] = ["a", "b", "c"].map((id) => ({ id, type: "events", size: "small" }));
  expect(moveWidgetTo(widgets, "a", "c").map((w) => w.id)).toEqual(["b", "c", "a"]);
  expect(widgets.map((w) => w.id)).toEqual(["a", "b", "c"]);
  expect(moveWidgetTo(widgets, "missing", "c")).toEqual(widgets);
});
