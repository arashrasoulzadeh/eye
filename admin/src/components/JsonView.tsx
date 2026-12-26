"use client";

import { useId, useState } from "react";
import { CopyButton } from "./CopyButton";
import { translate, useLanguage } from "./LanguageContext";

export function JsonView({ value }: { value: string }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const { language } = useLanguage();
  const t = (text: string) => translate(text, language);
  let pretty = value;
  try {
    pretty = JSON.stringify(JSON.parse(value), null, 2);
  } catch {
    // Preserve non-JSON payloads exactly.
  }
  if (!value || value === "null" || value === "{}") {
    return (
      <span dir="ltr" className="font-mono text-xs text-fg-muted">
        {value || "{}"}
      </span>
    );
  }

  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen(!open)}
        className="rounded px-1 py-0.5 font-mono text-xs text-accent hover:underline"
      >
        {t(open ? "Hide JSON" : "View JSON")}
      </button>
      {open && (
        <div id={id} className="mt-1 max-w-lg rounded-lg border border-border bg-surface-2 p-2">
          <div className="flex justify-end">
            <CopyButton value={value} label={t("Copy")} />
          </div>
          <pre dir="ltr" tabIndex={0} className="max-h-80 overflow-auto text-start text-xs text-fg">
            {pretty}
          </pre>
        </div>
      )}
    </div>
  );
}
