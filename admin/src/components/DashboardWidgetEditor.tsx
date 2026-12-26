"use client";

import { useState } from "react";
import { Dialog } from "./Dialog";
import { Button } from "./Button";
import { SmartSelect } from "./SmartSelect";
import { CustomDashboardWidget } from "./CustomDashboardWidget";
import { translate, useLanguage } from "./LanguageContext";
import { defaultCustomConfig, widgetColumns, widgetQueryConfig, WIDGETS } from "@/lib/dashboard-layout";
import type { DashboardWidget, WidgetType } from "@/lib/api";

export function DashboardWidgetEditor({ widget, tenant, from, to, onClose, onApply, onDuplicate, onRemove }: {
  widget: DashboardWidget; tenant: string; from: number; to: number;
  onClose: () => void; onApply: (widget: DashboardWidget) => void;
  onDuplicate: () => void; onRemove: () => void;
}) {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [draft, setDraft] = useState(widget);
  const [custom, setCustom] = useState(widget.type === "custom");
  const config = draft.config ?? defaultCustomConfig();
  const valid = !custom || (/^\s*SELECT\s/i.test(config.sql) &&
    (!config.timeRange || (config.timeRange.from > 0 && config.timeRange.to > config.timeRange.from)));
  return <Dialog title={t("Edit widget")} onClose={onClose}>
    <div className="space-y-4">
      <label className="eye-field">{t("Widget title")}
        <input value={draft.title ?? ""} maxLength={80} placeholder={t(WIDGETS[widget.type].label)}
          onChange={e => setDraft({ ...draft, title: e.target.value })} className="rounded border border-border bg-surface px-3 py-2" />
      </label>
      <div className="grid grid-cols-2 gap-3">
        <label className="eye-field">{t("Width")}
          <input type="number" min={1} max={12} value={widgetColumns(draft)}
            onChange={e => setDraft({ ...draft, columns: Math.max(1, Math.min(12 - (draft.gridX ?? 0), Number(e.target.value) || 1)) })}
            className="rounded border border-border bg-surface px-3 py-2" />
        </label>
        <label className="eye-field">{t("Height")}
          <input type="number" min={2} max={12} value={draft.rows ?? 5}
            onChange={e => setDraft({ ...draft, rows: Math.max(2, Math.min(12, Number(e.target.value) || 2)) })}
            className="rounded border border-border bg-surface px-3 py-2" />
        </label>
      </div>
      {widget.type !== "custom" && <label className="eye-field">{t("Data source")}
        <SmartSelect value={custom ? "custom" : "preset"} onChange={e => {
          const useQuery = e.target.value === "custom";
          setCustom(useQuery);
          if (useQuery && !draft.config) setDraft({ ...draft, config: widgetQueryConfig(widget.type) });
        }}
          className="rounded border border-border bg-surface px-3 py-2">
          <option value="preset">{t(WIDGETS[widget.type].label)}</option>
          <option value="custom">{t("Custom query")}</option>
        </SmartSelect>
      </label>}
      {custom && <>
      {widget.type !== "custom" && <p className="text-sm text-fg-muted">{t("Custom queries replace the preset data source.")}</p>}
      {["online", "retention", "technical", "funnel"].includes(widget.type) &&
        <p className="text-sm text-fg-muted">{t("The starter query uses event data and does not reproduce the specialized preset calculation.")}</p>}
        <label className="eye-field">{t("Widget time range")}
          <SmartSelect value={config.timeRange ? "fixed" : "dashboard"} className="rounded border border-border bg-surface px-3 py-2"
            onChange={e => setDraft(d => ({ ...d, config: { ...(d.config ?? defaultCustomConfig()),
              timeRange: e.target.value === "fixed" ? { from, to } : undefined } }))}>
            <option value="dashboard">{t("Dashboard time range")}</option>
            <option value="fixed">{t("Fixed time range")}</option>
          </SmartSelect>
        </label>
        {config.timeRange && <div className="grid gap-2 sm:grid-cols-2">
          {(["from", "to"] as const).map(key => {
            const value = config.timeRange![key];
            const date = new Date(value);
            const local = value > 0 && Number.isFinite(date.getTime())
              ? new Date(value - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16) : "";
            return <label key={key} className="eye-field">{t(key === "from" ? "From" : "To")}
              <input type="datetime-local" value={local} className="rounded border border-border bg-surface px-2 py-2"
                onChange={e => setDraft(d => ({ ...d, config: { ...(d.config ?? defaultCustomConfig()),
                  timeRange: { ...config.timeRange!, [key]: new Date(e.target.value).getTime() || 0 } } }))} />
            </label>;
          })}
          {!valid && <p className="text-sm text-danger">{t("Choose a valid time range.")}</p>}
        </div>}
        <CustomDashboardWidget config={config} editing tenant={tenant} from={from} to={to} refresh={0}
          onChange={patch => setDraft(d => ({ ...d, config: { ...(d.config ?? defaultCustomConfig()), ...patch } }))} />
      </>}
      <div className="flex flex-wrap gap-2">
        <Button disabled={!valid} onClick={() => {
          const type: WidgetType = custom ? "custom" : widget.type;
          onApply({ ...draft, type, config: custom ? config : undefined });
        }}>{t("Apply")}</Button>
        <Button variant="secondary" onClick={onDuplicate}>{t("Duplicate")}</Button>
        <Button variant="ghost" onClick={onRemove}>{t("Remove")}</Button>
      </div>
    </div>
  </Dialog>;
}
