"use client";

import { useState } from "react";
import { Dialog } from "./Dialog";
import { Button } from "./Button";
import { translate, useLanguage } from "./LanguageContext";
import { WIDGETS } from "@/lib/dashboard-layout";
import type { WidgetType } from "@/lib/api";

export function WidgetPreview({ type }: { type: WidgetType }) {
  const metric = ["events", "sessions", "users", "online", "retention"].includes(type);
  return (
    <svg viewBox="0 0 160 72" className="h-20 w-full rounded-md bg-surface-2 text-accent" aria-hidden="true">
      {metric ? <><rect x="14" y="13" width="48" height="5" rx="2" fill="currentColor" opacity=".4" />
        <rect x="14" y="29" width="65" height="13" rx="3" fill="currentColor" />
        <path d="M92 52l12-10 10 5 13-22 17 10" fill="none" stroke="currentColor" strokeWidth="3" /></> :
      type === "trend" || type === "custom" ? <><path d="M12 57H148M12 37H148M12 17H148" stroke="currentColor" opacity=".15" />
        <path d="M12 53l22-12 18 5 19-25 18 11 19-14 17 9 23-15" fill="none" stroke="currentColor" strokeWidth="3" /></> :
      type === "tenants" || type === "funnel" ? [118, 89, 61].map((w, i) => <rect key={w} x="15" y={13 + i * 18} width={w} height="10" rx="3" fill="currentColor" opacity={1 - i * .2} />) :
      [0, 1, 2, 3].map(i => <g key={i}><rect x="15" y={12 + i * 14} width={38 + i * 3} height="5" rx="2" fill="currentColor" opacity=".55" /><rect x="105" y={12 + i * 14} width="36" height="5" rx="2" fill="currentColor" opacity=".3" /></g>)}
    </svg>
  );
}

export function DashboardWidgetPicker({ onClose, onAdd }: { onClose: () => void; onAdd: (type: WidgetType) => void }) {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [selected, setSelected] = useState<WidgetType>("custom");
  const [search, setSearch] = useState("");
  const types = (Object.keys(WIDGETS) as WidgetType[]).filter(type =>
    t(WIDGETS[type].label).toLocaleLowerCase().includes(search.toLocaleLowerCase()));
  return <Dialog title={t("Add widget")} onClose={onClose}>
    <div className="space-y-4">
      <input type="search" aria-label={t("Search widgets")} placeholder={t("Search widgets")} value={search}
        onChange={e => setSearch(e.target.value)} className="w-full rounded-lg border border-border bg-surface px-3 py-2" />
      <div className="grid gap-2 sm:grid-cols-2">
        {types.map(type => <button key={type} type="button" aria-pressed={selected === type} onClick={() => setSelected(type)}
          className={`space-y-1 rounded-lg border p-2 text-start ${selected === type ? "border-accent bg-accent/5" : "border-border hover:bg-surface-2"}`}>
          <WidgetPreview type={type} /><span className="block text-sm font-medium">{t(WIDGETS[type].label)}</span>
        </button>)}
      </div>
      {!types.length && <p>{t("No results found.")}</p>}
      <p className="text-sm text-fg-muted">{t(WIDGETS[selected].description)}</p>
      <Button onClick={() => onAdd(selected)}>{t("Add widget")}</Button>
    </div>
  </Dialog>;
}
