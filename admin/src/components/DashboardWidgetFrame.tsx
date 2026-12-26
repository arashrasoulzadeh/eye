"use client";

import { ControlInput, ControlSelect } from "@/components/DesignSystem";
import type { ReactNode } from "react";
import { Button } from "@/components/Button";
import { translate, useLanguage } from "@/components/LanguageContext";
import type { DashboardWidget, WidgetSize, WidgetType } from "@/lib/api";
import { WIDGETS } from "@/lib/dashboard-layout";

const sizes: WidgetSize[] = ["small", "wide", "full"];
const sizeLabels = { small: "Small", wide: "Wide", full: "Full width" };
const metricTypes: WidgetType[] = ["events", "sessions", "users", "online", "retention"];
const iconPaths: Record<WidgetType, string> = {
  events: "M3 12h4l3-8 4 16 3-8h4",
  sessions: "M8 3v3m8-3v3M4 9h16M5 5h14v15H5z",
  users:
    "M16 20v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2m6-10a4 4 0 1 0 0-8 4 4 0 0 0 0 8m8 10v-2a4 4 0 0 0-3-4m1-12a4 4 0 0 1 0 8",
  online: "M4 12a8 8 0 0 1 16 0M7 12a5 5 0 0 1 10 0m-5 0v7m-2 0h4",
  retention: "M20 11a8 8 0 1 1-3-6M17 2v4h4",
  trend: "M3 19h18M4 15l5-5 4 3 7-9",
  tenants: "M4 20V5h10v15m0-10h6v10M7 8h4m-4 4h4m-4 4h4m-8 4h18",
  top_events: "M8 6h12M8 12h12M8 18h12M4 6h1m-1 6h1m-1 6h1",
  funnel: "M3 4h18l-7 8v7l-4 2v-9z",
  technical: "M4 19V9m5 10V5m5 14v-7m5 7V3",
};

export function DashboardWidgetFrame({
  widget,
  editing,
  index,
  count,
  onChange,
  onMove,
  onRemove,
  children,
}: {
  widget: DashboardWidget;
  editing: boolean;
  index: number;
  count: number;
  onChange: (patch: Partial<DashboardWidget>) => void;
  onMove: (offset: number) => void;
  onRemove: () => void;
  children: ReactNode;
}) {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const metric = metricTypes.includes(widget.type);
  return (
    <article
      className={`eye-surface min-w-0 overflow-hidden ${
        widget.size === "full" ? "md:col-span-12" : widget.size === "wide" ? "md:col-span-6" : "md:col-span-3"
      }`}
    >
      <div
        className={`flex items-center justify-between gap-2 px-4 py-3 ${metric ? "" : "border-b border-border"}`}
      >
        <h2 className={metric ? "text-sm font-medium text-fg-muted" : "text-sm font-semibold text-fg"}>
          <bdi>{widget.title || t(WIDGETS[widget.type].label)}</bdi>
        </h2>
        <span
          aria-hidden="true"
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-accent/10 text-accent"
        >
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.7"
            strokeLinecap="round"
            strokeLinejoin="round"
            className="h-4 w-4"
          >
            <path d={iconPaths[widget.type]} />
          </svg>
        </span>
      </div>
      {editing && (
        <div className="mx-4 mb-2 flex flex-wrap items-center gap-2 rounded-lg bg-surface-2 p-2 text-xs print:hidden">
          <label className="flex flex-col gap-1">
            {t("Widget title")}
            <ControlInput
              maxLength={80}
              placeholder={t(WIDGETS[widget.type].label)}
              value={widget.title ?? ""}
              onChange={(e) => onChange({ title: e.target.value })}
              className="w-32 rounded border border-border bg-surface px-2 py-1"
            />
          </label>
          <label className="flex flex-col gap-1">
            {t("Size")}
            <ControlSelect
              value={widget.size}
              onChange={(e) => onChange({ size: e.target.value as WidgetSize })}
              className="rounded border border-border bg-surface px-2 py-1"
            >
              {sizes.map((size) => (
                <option key={size} value={size}>
                  {t(sizeLabels[size])}
                </option>
              ))}
            </ControlSelect>
          </label>
          <Button variant="ghost" disabled={index === 0} onClick={() => onMove(-1)}>
            {t("Move up")}
          </Button>
          <Button variant="ghost" disabled={index === count - 1} onClick={() => onMove(1)}>
            {t("Move down")}
          </Button>
          <Button variant="ghost" onClick={onRemove}>
            {t("Remove")}
          </Button>
        </div>
      )}
      {children}
    </article>
  );
}
