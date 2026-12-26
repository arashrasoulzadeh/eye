"use client";
import { ControlInput } from "@/components/DesignSystem";
import { useState } from "react";
import { translate, useLanguage } from "./LanguageContext";

type Report = { id: string; name: string; query: string };
type Props = {
  tenantId: string;
  report: Report;
  disabled: boolean;
  onRename: (tenantId: string, id: string, name: string, query: string) => void;
};

export function SavedReportRename({ tenantId, report, disabled, onRename }: Props) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(report.name);
  if (!editing) {
    return (
      <button
        type="button"
        disabled={disabled}
        onClick={() => {
          setName(report.name);
          setEditing(true);
        }}
        className="text-accent disabled:opacity-50"
      >
        {t("Rename")}
      </button>
    );
  }
  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        const trimmed = name.trim();
        if (disabled || !trimmed || trimmed.length > 100) return;
        onRename(tenantId, report.id, trimmed, report.query);
        setEditing(false);
      }}
    >
      <ControlInput
        aria-label={t("Name")}
        value={name}
        onChange={(e) => setName(e.target.value)}
        maxLength={100}
        disabled={disabled}
        className="rounded border border-border bg-surface-2 px-2 py-1 text-sm"
      />
      <button type="submit" disabled={disabled || !name.trim()} className="text-accent disabled:opacity-50">
        {t("Save")}
      </button>
      <button type="button" onClick={() => setEditing(false)} className="text-fg-muted">
        {t("Cancel")}
      </button>
    </form>
  );
}
