"use client";

import { useRef, type CSSProperties, type PointerEvent, type ReactNode } from "react";
import { translate, useLanguage } from "./LanguageContext";
import type { DashboardWidget } from "@/lib/api";
import { WIDGETS, widgetColumns } from "@/lib/dashboard-layout";
import { GRID_GAP, GRID_ROW_HEIGHT } from "@/lib/dashboard-grid";

type GridPatch = Partial<Pick<DashboardWidget, "gridX" | "gridY" | "columns" | "rows">>;

export function DashboardWidgetFrame({ widget, editing, onEdit, onGridStart, onGridChange, children }: {
  widget: DashboardWidget; editing: boolean; onEdit: () => void;
  onGridStart: () => void; onGridChange: (patch: GridPatch) => void; children: ReactNode;
}) {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const gesture = useRef<{ x: number; y: number; gridX: number; gridY: number; columns: number; rows: number; stepX: number; rtl: boolean; resize: boolean } | null>(null);
  const columns = widgetColumns(widget);
  const rows = widget.rows ?? 2;
  const x = widget.gridX ?? 0;
  const y = widget.gridY ?? 0;

  function start(event: PointerEvent<HTMLButtonElement>, resize: boolean) {
    if (event.button !== 0) return;
    const grid = event.currentTarget.closest("[data-dashboard-grid]");
    if (!grid) return;
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    gesture.current = { x: event.clientX, y: event.clientY, gridX: x, gridY: y, columns, rows,
      stepX: (grid.getBoundingClientRect().width + GRID_GAP) / 12,
      rtl: getComputedStyle(grid).direction === "rtl", resize };
    onGridStart();
  }
  function move(event: PointerEvent<HTMLButtonElement>) {
    const g = gesture.current;
    if (!g) return;
    const dx = Math.round((event.clientX - g.x) / g.stepX) * (g.rtl ? -1 : 1);
    const dy = Math.round((event.clientY - g.y) / (GRID_ROW_HEIGHT + GRID_GAP));
    onGridChange(g.resize
      ? { columns: Math.max(1, Math.min(12 - g.gridX, g.columns + dx)), rows: Math.max(2, Math.min(12, g.rows + dy)) }
      : { gridX: Math.max(0, Math.min(12 - g.columns, g.gridX + dx)), gridY: Math.max(0, Math.min(360, g.gridY + dy)) });
  }
  function keyboard(key: string, resize: boolean, rtl: boolean) {
    const dx = key === "ArrowRight" ? (rtl ? -1 : 1) : key === "ArrowLeft" ? (rtl ? 1 : -1) : 0;
    const dy = key === "ArrowDown" ? 1 : key === "ArrowUp" ? -1 : 0;
    if (!dx && !dy) return false;
    onGridStart();
    onGridChange(resize
      ? { columns: Math.max(1, Math.min(12 - x, columns + dx)), rows: Math.max(2, Math.min(12, rows + dy)) }
      : { gridX: Math.max(0, Math.min(12 - columns, x + dx)), gridY: Math.max(0, Math.min(360, y + dy)) });
    return true;
  }
  function handle(resize: boolean) {
    return <button type="button" aria-label={t(resize ? "Resize widget" : "Drag widget")}
      title={t(resize ? "Resize widget" : "Drag widget")}
      className={resize ? "absolute bottom-1 end-1 z-10 touch-none cursor-se-resize rounded px-2 text-fg-muted" : "touch-none cursor-grab rounded px-2 py-1 text-fg-muted active:cursor-grabbing"}
      onPointerDown={e => start(e, resize)} onPointerMove={move}
      onPointerUp={() => { gesture.current = null; }} onPointerCancel={() => { gesture.current = null; }}
      onLostPointerCapture={() => { gesture.current = null; }}
      onKeyDown={e => {
        if (keyboard(e.key, resize, getComputedStyle(e.currentTarget).direction === "rtl")) e.preventDefault();
      }}>{resize ? "◢" : "⠿"}</button>;
  }
  return <article className="eye-surface eye-widget-grid-item relative flex min-w-0 flex-col overflow-hidden"
    style={{ order: y * 12 + x, "--widget-columns": columns, "--widget-x": x + 1, "--widget-y": y + 1, "--widget-rows": rows } as CSSProperties}>
    <div className="flex shrink-0 items-center justify-between gap-2 border-b border-border px-4 py-2">
      <h2 className="min-w-0 truncate text-sm font-semibold text-fg"><bdi>{widget.title || t(WIDGETS[widget.type].label)}</bdi></h2>
      {editing && <div className="flex items-center gap-1">{handle(false)}
        <button type="button" onClick={onEdit} className="rounded px-2 py-1 text-xs text-accent hover:bg-surface-2">{t("Edit")}</button>
      </div>}
    </div>
    <div className="min-h-0 flex-1 overflow-auto">{children}</div>
    {editing && handle(true)}
  </article>;
}
