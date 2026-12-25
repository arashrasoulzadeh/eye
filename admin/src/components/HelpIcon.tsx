"use client";

import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { translate, useLanguage } from "./LanguageContext";

export function HelpIcon({ title, children }: { title: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const id = useId();
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    function outside(event: MouseEvent) {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", outside);
    return () => document.removeEventListener("mousedown", outside);
  }, [open]);

  function close() {
    setOpen(false);
    trigger.current?.focus();
  }

  return (
    <div ref={root} className="relative" onKeyDown={event => {
      if (open && event.key === "Escape") { event.preventDefault(); close(); }
    }}>
      <button ref={trigger} type="button" aria-label={`${t("Help")}: ${title}`} aria-expanded={open} aria-controls={id}
        title={t("Help")} onClick={() => setOpen(value => !value)}
        className="inline-flex size-8 items-center justify-center rounded-full border bg-surface text-sm font-semibold text-fg-muted hover:border-accent hover:text-accent">?</button>
      {open && <div id={id} role="region" aria-label={`${t("Help")}: ${title}`}
        className="absolute end-0 top-full z-50 mt-2 w-[min(20rem,calc(100vw-2rem))] rounded-xl border bg-surface p-4 text-sm shadow-lg">
        <div className="mb-2 flex items-center justify-between gap-3 font-medium text-fg">
          <span>{title}</span>
          <button type="button" aria-label={t("Close help")} onClick={close} className="rounded px-2 py-1 text-fg-muted hover:bg-surface-2">×</button>
        </div>
        <p className="leading-6 text-fg-muted">{children}</p>
      </div>}
    </div>
  );
}
