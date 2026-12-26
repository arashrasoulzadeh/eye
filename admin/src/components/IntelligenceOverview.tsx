"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { Button, Notice, Section } from "./DesignSystem";
import { translate, useLanguage } from "./LanguageContext";

export function IntelligenceOverview({ tenant, onNavigate }: { tenant: string; onNavigate: (tab: string) => void }) {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [revision, refresh] = useState(0);
  const [data, setData] = useState<{
    quality: Awaited<ReturnType<typeof api.intelligence.quality>> | null;
    alerts: Awaited<ReturnType<typeof api.intelligence.alerts>> | null;
    suggestions: Awaited<ReturnType<typeof api.intelligence.suggestions>> | null;
  }>();
  useEffect(() => {
    let active = true;
    Promise.allSettled([api.intelligence.quality(tenant), api.intelligence.alerts(tenant), api.intelligence.suggestions(tenant)])
      .then(([quality, alerts, suggestions]) => {
        if (active) setData({
          quality: quality.status === "fulfilled" ? quality.value : null,
          alerts: alerts.status === "fulfilled" ? alerts.value : null,
          suggestions: suggestions.status === "fulfilled" ? suggestions.value : null,
        });
      });
    return () => { active = false; };
  }, [tenant, revision]);
  if (!data) return <p role="status">{t("Loading…")}</p>;
  const { quality, alerts, suggestions } = data;
  return <div className="space-y-4">
    <div className="flex items-center justify-between gap-3">
      <p className="text-sm text-fg-muted">{t("Review items that need attention in this tenant.")}</p>
      <Button variant="secondary" onClick={() => refresh(n => n + 1)}>{t("Refresh")}</Button>
    </div>
    {(!quality || !alerts || !suggestions) && <Notice tone="danger">{t("Intelligence data unavailable.")}</Notice>}
    <div className="grid gap-3 md:grid-cols-3">
      {[
        { title: "Open alerts", value: alerts?.length, tab: "quality" },
        { title: "Label suggestions", value: suggestions?.length, tab: "profiles" },
        { title: "Coverage score", value: quality?.coverage_score, tab: "quality" },
      ].map(item => <button key={item.title} type="button" onClick={() => onNavigate(item.tab)}
        className="rounded-xl border border-border bg-surface p-4 text-start hover:bg-surface-2">
        <span className="block text-sm text-fg-muted">{t(item.title)}</span>
        <strong className="text-2xl text-fg">{item.value ?? "—"}</strong>
      </button>)}
    </div>
    <Section title={t("Intelligence alerts")} action={<Button variant="secondary" onClick={() => onNavigate("quality")}>{t("Review")}</Button>}>
      <div className="divide-y divide-border">{alerts?.length ? alerts.slice(0, 5).map(alert =>
        <div key={alert.ID} className="px-4 py-3 text-sm"><strong>{alert.Severity}</strong> · {alert.Message}</div>
      ) : <p className="p-4 text-sm text-fg-muted">{t(alerts ? "No open alerts" : "Intelligence data unavailable.")}</p>}</div>
    </Section>
    <Section title={t("Label suggestions")} action={<Button variant="secondary" onClick={() => onNavigate("profiles")}>{t("Review")}</Button>}>
      <div className="divide-y divide-border">{suggestions?.length ? suggestions.slice(0, 5).map(item =>
        <div key={item.fingerprint + item.label} className="flex justify-between gap-3 px-4 py-3 text-sm">
          <span className="truncate">{item.label} · {item.fingerprint}</span><span>{(item.confidence * 100).toFixed(0)}%</span>
        </div>
      ) : <p className="p-4 text-sm text-fg-muted">{t(suggestions ? "No label suggestions" : "Intelligence data unavailable.")}</p>}</div>
    </Section>
  </div>;
}
