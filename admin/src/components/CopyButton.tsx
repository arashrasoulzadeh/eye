"use client";

import { translate, useLanguage } from "./LanguageContext";
import { useClipboardFeedback } from "./useClipboardFeedback";

export function CopyButton({ value, label }: { value: string; label?: string }) {
  const { language } = useLanguage();
  const t = (text: string) => translate(text, language);
  const { status, copy } = useClipboardFeedback(1200);
  return (
    <span className="inline-flex max-w-full flex-wrap items-baseline gap-1"><button type="button" onClick={() => void copy(value)}
      className="font-mono text-xs text-fg-muted hover:text-accent"
      title={t("Copy to clipboard")}>
      {status === "copied" ? t("Copied") : label || value}
    </button>{status === "error" && <span role="alert" className="text-xs text-danger">{t("Could not copy values.")}</span>}</span>
  );
}
