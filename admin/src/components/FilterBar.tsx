"use client";

import { useState, type ReactNode } from "react";
import { translate, useLanguage } from "./LanguageContext";

export type ActiveFilter = { key: string; label: string; value: string; onRemove?: () => void };

export function FilterBar({ children, advanced, filters, onClear }: {
  children: ReactNode;
  advanced?: ReactNode;
  filters: ActiveFilter[];
  onClear: () => void;
}) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [expanded, setExpanded] = useState(false);
  return (
    <section aria-label={t("Filters")} className="eye-section mt-4">
      <div className="flex flex-wrap items-end gap-3 p-4">{children}</div>
      {advanced && <div className="border-t border-border px-4 py-2">
        <button type="button" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}
          className="text-sm font-medium text-accent">{t("Advanced filters")}</button>
        {expanded && <div className="flex flex-wrap items-end gap-3 py-3">{advanced}</div>}
      </div>}
      {filters.length > 0 && <div className="flex flex-wrap items-center gap-2 border-t border-border px-4 py-2">
        {filters.map(filter => <span key={filter.key} className="inline-flex items-center gap-2 rounded-full bg-surface-2 px-3 py-1 text-xs text-fg">
          <bdi>{t(filter.label)}: {filter.value}</bdi>
          {filter.onRemove && <button type="button" onClick={filter.onRemove}
            aria-label={t("Remove filter") + " " + t(filter.label)}>×</button>}
        </span>)}
        <button type="button" onClick={onClear} className="px-2 py-1 text-xs font-medium text-accent">{t("Clear all filters")}</button>
      </div>}
    </section>
  );
}
