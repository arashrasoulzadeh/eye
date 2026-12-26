import type { DashboardWidget } from "@/lib/api";
import { widgetColumns } from "@/lib/dashboard-layout";

type Position = { gridX: number; gridY: number; columns: number; rows: number };
export const GRID_COLUMNS = 12;
export const GRID_ROW_HEIGHT = 72;
export const GRID_GAP = 16;

function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(max, Math.round(Number.isFinite(value) ? value : min)));
}

function position(widget: DashboardWidget): Position {
  const columns = clamp(widgetColumns(widget), 1, GRID_COLUMNS);
  return {
    columns,
    rows: clamp(widget.rows ?? (widget.size === "small" ? 2 : widget.size === "full" ? 6 : 5), 2, 12),
    gridX: clamp(widget.gridX ?? 0, 0, GRID_COLUMNS - columns),
    gridY: clamp(widget.gridY ?? 0, 0, 360),
  };
}

function overlaps(a: Position, b: Position) {
  return a.gridX < b.gridX + b.columns && a.gridX + a.columns > b.gridX &&
    a.gridY < b.gridY + b.rows && a.gridY + a.rows > b.gridY;
}

function available(p: Position, occupied: Position[]) {
  return !occupied.some(other => overlaps(p, other));
}

function findSpace(p: Position, occupied: Position[]): Position {
  if (available(p, occupied)) return p;
  for (let y = 0; y <= 720; y++) {
    for (let x = 0; x <= GRID_COLUMNS - p.columns; x++) {
      const candidate = { ...p, gridX: x, gridY: y };
      if (available(candidate, occupied)) return candidate;
    }
  }
  return p;
}

export function arrangeWidgets(widgets: DashboardWidget[]): DashboardWidget[] {
  const occupied: Position[] = [];
  return widgets.map(widget => {
    const p = position(widget);
    // Legacy widgets have no coordinates. Start at the first free cell.
    if (!widget.rows) {
      p.gridX = 0;
      p.gridY = 0;
    }
    const placed = findSpace(p, occupied);
    occupied.push(placed);
    return { ...widget, ...placed };
  });
}

export function placeWidget(widgets: DashboardWidget[], id: string, patch: Partial<Position>): DashboardWidget[] {
  const current = widgets.find(widget => widget.id === id);
  if (!current) return widgets;
  const target = position({ ...current, ...patch });
  const occupied = [target];
  return widgets.map(widget => {
    if (widget.id === id) return { ...widget, ...target };
    const placed = findSpace(position(widget), occupied);
    occupied.push(placed);
    return { ...widget, ...placed };
  });
}
