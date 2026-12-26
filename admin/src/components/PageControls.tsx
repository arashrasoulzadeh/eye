"use client";

import { translate, useLanguage } from "./LanguageContext";

export function PageControls({ page, total, size, onChange, disabled = false }: {
  page: number; total: number; size: number; onChange: (page: number) => void; disabled?: boolean;
}) {
  const { language } = useLanguage();
  const pages = Math.max(1, Math.ceil(total / size));
  const button = "rounded-md border border-border px-3 py-1.5 hover:bg-surface-2 disabled:opacity-40";
  return <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border px-4 py-3 text-xs text-fg-muted">
    <span>{translate("Page {page} of {pages}", language).replace("{page}", String(page + 1)).replace("{pages}", String(pages))} · {total.toLocaleString(language)}</span>
    <div className="flex gap-2">
      <button type="button" className={button} disabled={disabled || page === 0} onClick={() => onChange(page - 1)}>{translate("Prev", language)}</button>
      <button type="button" className={button} disabled={disabled || page + 1 >= pages} onClick={() => onChange(page + 1)}>{translate("Next", language)}</button>
    </div>
  </div>;
}
