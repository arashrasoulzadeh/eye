"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Section, PageHeader, Notice } from "@/components/DesignSystem";
import { Button } from "@/components/Button";
import { StatCard } from "@/components/Card";
import { Badge } from "@/components/Badge";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api } from "@/lib/api";
import Link from "next/link";

type Summary = {
  slo: Awaited<ReturnType<typeof api.slo>> | null;
  anomalies: number | null;
  deadLetters: number | null;
  alerts: number | null;
};

const empty: Summary = { slo: null, anomalies: null, deadLetters: null, alerts: null };

export default function HealthPage() {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [summary, setSummary] = useState<Summary>(empty);
  const [errors, setErrors] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const generation = useRef(0);

  const load = useCallback(async () => {
    const current = ++generation.current;
    setLoading(true);
    const [slo, anomalies, dead, alerts] = await Promise.allSettled([
      api.slo(),
      api.operations.anomalies(),
      api.operations.deadLetters({ limit: 1 }),
      api.alerts.list(""),
    ]);
    if (current !== generation.current) return;
    const failures: string[] = [];
    if (slo.status === "rejected") failures.push("SLO unavailable");
    if (anomalies.status === "rejected") failures.push("Anomalies unavailable");
    if (dead.status === "rejected") failures.push("Dead letters unavailable");
    if (alerts.status === "rejected") failures.push("Alerts unavailable");
    setSummary({
      slo: slo.status === "fulfilled" ? slo.value : null,
      anomalies: anomalies.status === "fulfilled" && Array.isArray(anomalies.value) ? anomalies.value.length : null,
      deadLetters: dead.status === "fulfilled" ? dead.value?.total ?? null : null,
      alerts: alerts.status === "fulfilled" && Array.isArray(alerts.value) ? alerts.value.filter((item) => item.Enabled).length : null,
    });
    setErrors(failures);
    setLoading(false);
  }, []);

  useEffect(() => {
    const requests = generation;
    void load();
    return () => { requests.current++; };
  }, [load]);

  const { slo, anomalies, deadLetters, alerts } = summary;
  const number = (value: number | null) => value === null ? "—" : value.toLocaleString(language);
  return (
    <div>
      <PageHeader
        title={t("Health Center")}
        description={t("Reliability, anomalies, alerts, and delivery backlog.")}
        actions={<Button variant="secondary" loading={loading} onClick={() => void load()}>{t("Refresh")}</Button>}
      />
      {errors.length > 0 && (
        <div className="mt-4">
          <Notice tone="danger" action={<Button variant="secondary" loading={loading} onClick={() => void load()}>{t("Retry")}</Button>}>
            {errors.map(t).join(" · ")}
          </Notice>
        </div>
      )}
      <div className="mt-6 grid grid-cols-2 gap-3 lg:grid-cols-4" aria-busy={loading}>
        <StatCard label={t("Availability")} value={slo ? `${(slo.availability * 100).toFixed(2)}%` : "—"} hint={t("Current SLO window")} />
        <StatCard label={t("Error budget")} value={slo ? `${(slo.error_budget_remaining * 100).toFixed(1)}%` : "—"} hint={t("Remaining")} />
        <StatCard label={t("Anomalies")} value={number(anomalies)} hint={t("Detected now")} />
        <StatCard label={t("Dead letters")} value={number(deadLetters)} hint={alerts === null ? t("Alerts unavailable") : `${number(alerts)} · ${t("Active alerts")}`} />
      </div>
      <Section title={t("Recommended workflow")} className="mt-6">
        <div className="grid gap-3 p-5 text-sm sm:grid-cols-3">
          {[
            ["/slo", "Check SLO"],
            ["/anomalies", "Review anomalies"],
            ["/dead-letters", "Review dead letters"],
          ].map(([href, label]) => <Link key={href} href={href} className="rounded-lg border border-border p-3 font-medium text-accent hover:bg-surface-2">{t(label)} →</Link>)}
        </div>
        {slo && <div className="px-5 pb-4"><Badge tone={slo.within_slo ? "success" : "danger"}>{t(slo.within_slo ? "Within SLO" : "Action required")}</Badge></div>}
      </Section>
    </div>
  );
}
