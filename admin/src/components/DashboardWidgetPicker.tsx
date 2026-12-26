"use client";

import { useState } from "react";
import { Dialog } from "./Dialog";
import { Button } from "./Button";
import { translate, useLanguage } from "./LanguageContext";
import { WIDGETS } from "@/lib/dashboard-layout";
import type { WidgetType, WidgetVisualization } from "@/lib/api";
import { widgetTemplates, type WidgetTemplate } from "@/lib/widget-templates";

export function WidgetPreview({ type, visualization }: { type: WidgetType; visualization?: WidgetVisualization }) {
  const metric = visualization ? visualization === "metric" : ["events", "sessions", "users", "online", "retention"].includes(type);
  return (
    <svg viewBox="0 0 160 72" className="h-20 w-full rounded-md bg-surface-2 text-accent" aria-hidden="true">
      {metric ? <><rect x="14" y="13" width="48" height="5" rx="2" fill="currentColor" opacity=".4" />
        <rect x="14" y="29" width="65" height="13" rx="3" fill="currentColor" />
        <path d="M92 52l12-10 10 5 13-22 17 10" fill="none" stroke="currentColor" strokeWidth="3" /></> :
      visualization === "pie" ? <><circle cx="80" cy="36" r="26" fill="currentColor" opacity=".3" />
        <path d="M80 36V10a26 26 0 0 1 25 33Z" fill="currentColor" /></> :
      visualization === "bar" ? [30, 48, 23, 39, 19].map((h, i) => <rect key={i} x={16 + i * 27} y={61 - h} width="16" height={h} rx="2" fill="currentColor" opacity=".75" />) :
      visualization === "table" ? [0, 1, 2, 3].map(i => <g key={i}><rect x="14" y={12 + i * 14} width="58" height="5" rx="2" fill="currentColor" opacity=".6" /><rect x="92" y={12 + i * 14} width="50" height="5" rx="2" fill="currentColor" opacity=".3" /></g>) :
      visualization === "line" || type === "trend" || type === "custom" ? <><path d="M12 57H148M12 37H148M12 17H148" stroke="currentColor" opacity=".15" />
        <path d="M12 53l22-12 18 5 19-25 18 11 19-14 17 9 23-15" fill="none" stroke="currentColor" strokeWidth="3" /></> :
      type === "tenants" || type === "funnel" ? [118, 89, 61].map((w, i) => <rect key={w} x="15" y={13 + i * 18} width={w} height="10" rx="3" fill="currentColor" opacity={1 - i * .2} />) :
      [0, 1, 2, 3].map(i => <g key={i}><rect x="15" y={12 + i * 14} width={38 + i * 3} height="5" rx="2" fill="currentColor" opacity=".55" /><rect x="105" y={12 + i * 14} width="36" height="5" rx="2" fill="currentColor" opacity=".3" /></g>)}
    </svg>
  );
}

export function DashboardWidgetPicker({ onClose, onAdd }: { onClose: () => void; onAdd: (type: WidgetType, template?: WidgetTemplate) => void }) {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [selected, setSelected] = useState("builtin:custom");
  const [search, setSearch] = useState("");
  const [group, setGroup] = useState("All");
  const entries = [
    ...(Object.keys(WIDGETS) as WidgetType[]).map(type => ({ id: "builtin:" + type, type, group: "Built-in", label: WIDGETS[type].label, template: undefined as WidgetTemplate | undefined })),
    ...widgetTemplates.map(template => ({ id: template.id, type: "custom" as WidgetType, group: template.group, label: template.label, template })),
  ];
  const groups = ["All", ...new Set(entries.map(entry => entry.group))];
  const matches = entries.filter(entry => (group === "All" || group === entry.group) &&
    (t(entry.label) + " " + t(entry.group)).toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
  const choice = matches.find(entry => entry.id === selected);
  return <Dialog title={t("Add widget")} onClose={onClose}>
    <div className="space-y-4">
      <input type="search" aria-label={t("Search widgets")} placeholder={t("Search widgets")} value={search}
        onChange={e => setSearch(e.target.value)} className="w-full rounded-lg border border-border bg-surface px-3 py-2" />
      <div className="flex flex-wrap gap-1" aria-label={t("Widget groups")}>
        {groups.map(name => <button key={name} type="button" aria-pressed={group === name} onClick={() => setGroup(name)}
          className={`rounded-lg border px-2 py-1 text-xs ${group === name ? "border-accent text-accent" : "border-border"}`}>{t(name)}</button>)}
      </div>
      <div className="grid max-h-80 gap-2 overflow-y-auto sm:grid-cols-2">
        {matches.map(entry => <button key={entry.id} type="button" aria-label={t(entry.label)} aria-pressed={selected === entry.id} onClick={() => setSelected(entry.id)}
          className={`space-y-1 rounded-lg border p-2 text-start ${selected === entry.id ? "border-accent bg-accent/5" : "border-border hover:bg-surface-2"}`}>
          <WidgetPreview type={entry.type} visualization={entry.template?.config.visualization} /><span className="block text-sm font-medium">{t(entry.label)}</span>
          <span className="block text-xs text-fg-muted">{t(entry.group)}</span>
        </button>)}
      </div>
      {!matches.length && <p>{t("No results found.")}</p>}
      {choice && !choice.template && <p className="text-sm text-fg-muted">{t(WIDGETS[choice.type].description)}</p>}
      <Button disabled={!choice} onClick={() => choice && onAdd(choice.type, choice.template && { ...choice.template, label: t(choice.label) })}>{t("Add widget")}</Button>
    </div>
  </Dialog>;
}
