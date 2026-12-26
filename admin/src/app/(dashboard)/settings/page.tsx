"use client";

import { useCallback, useEffect, useState } from "react";
import { PageHeader, Section, Notice } from "@/components/DesignSystem";
import { FormField } from "@/components/FormField";
import { Input } from "@/components/Input";
import { Button } from "@/components/Button";
import { useToast } from "@/components/Toast";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api, ApiError, type RuntimeSettings } from "@/lib/api";

const MAX_RETENTION_HOURS = 2562047;

function wholeNumber(value: string, max = Number.MAX_SAFE_INTEGER) {
  const number = Number(value);
  return value.trim() !== "" && Number.isSafeInteger(number) && number >= 1 && number <= max;
}

export default function SettingsPage() {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { push } = useToast();
  const [settings, setSettings] = useState<RuntimeSettings | null>(null);
  const [retention, setRetention] = useState("");
  const [rate, setRate] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [loadError, setLoadError] = useState(false);

  const apply = useCallback((value: RuntimeSettings) => {
    setSettings(value);
    setRetention(String(value.RetentionHours));
    setRate(String(value.RateLimitPerSecond));
  }, []);
  const load = useCallback(async () => {
    setLoading(true);
    setLoadError(false);
    try {
      apply(await api.settings.get());
    } catch {
      setLoadError(true);
    } finally { setLoading(false); }
  }, [apply]);
  useEffect(() => { void load(); }, [load]);

  const dirty = !!settings && (retention !== String(settings.RetentionHours) || rate !== String(settings.RateLimitPerSecond));
  const retentionValid = wholeNumber(retention, MAX_RETENTION_HOURS);
  const rateValid = wholeNumber(rate);
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = ""; };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  async function save() {
    if (!dirty || !retentionValid || !rateValid || saving) return;
    setSaving(true);
    try {
      apply(await api.settings.update({ retention_hours: Number(retention), rate_limit_per_second: Number(rate) }));
      push("success", "Settings saved — the retention job and ingest rate limit pick this up immediately, no restart needed");
    } catch (error) {
      push("error", error instanceof ApiError ? error.message : "Failed to save settings");
    } finally { setSaving(false); }
  }

  return <div>
    <PageHeader title={t("Settings")} description={t("Manage live retention and ingest limits.")} />
    {loadError && <Notice tone="danger" action={<Button variant="secondary" onClick={() => void load()}>{t("Retry")}</Button>}>
      {t("Failed to load settings")}</Notice>}
    <Section title={t("Retention & rate limit")} className="mt-4">
      <form className="space-y-4 p-4" onSubmit={event => { event.preventDefault(); void save(); }} noValidate>
        <div className="grid gap-4 sm:grid-cols-2">
          <FormField label={t("Retention (hours)")} error={!loading && !retentionValid ? t("Enter a whole number between 1 and 2562047.") : undefined}>
            <Input type="number" min={1} max={MAX_RETENTION_HOURS} step={1} value={retention}
              onChange={event => setRetention(event.target.value)} disabled={loading || saving || !settings} />
          </FormField>
          <FormField label={t("Ingest rate limit (events/sec)")} error={!loading && !rateValid ? t("Enter a positive whole number.") : undefined}>
            <Input type="number" min={1} step={1} value={rate}
              onChange={event => setRate(event.target.value)} disabled={loading || saving || !settings} />
          </FormField>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" loading={saving} disabled={loading || !dirty || !retentionValid || !rateValid}>{t("Save")}</Button>
          {dirty && <><Button type="button" variant="secondary" disabled={saving} onClick={() => settings && apply(settings)}>{t("Discard changes")}</Button>
            <span role="status" className="text-sm text-fg-muted">{t("Unsaved changes")}</span></>}
        </div>
        {settings && <p className="text-xs text-fg-muted">{t("Last updated")}: {settings.UpdatedAt
          ? new Date(settings.UpdatedAt * 1000).toLocaleString(language === "fa" ? "fa-IR" : "en")
          : t("Never (showing defaults)")}</p>}
      </form>
    </Section>
    <p className="mt-4 text-sm text-fg-muted">{t("Adaptive sampling follows system load and is shown on the dashboard.")}</p>
  </div>;
}
