"use client";
import { PageHeader, Section } from "@/components/DesignSystem";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";

import { Button } from "@/components/Button";
import { Combobox } from "@/components/Combobox";
import { useTenant } from "@/components/TenantContext";
import { translate, useLanguage } from "@/components/LanguageContext";
import { useTimeRange } from "@/components/TimeRangeContext";
import { formatRetention } from "@/lib/retention-format";
type Row = { cohort_period: string; cohort_size: number; active_by_n: number[]; retained_pct: number[] };
export default function RetentionPage() {
  const { tenantId: tenant, tenants, setTenantId: setGlobalTenant, loading: scopeLoading } = useTenant();
  const { from: globalFrom, to: globalTo } = useTimeRange();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [granularity, setGranularity] = useState<"daily" | "weekly">("daily");
  const [snapshot, setSnapshot] = useState<{ key: string; rows: Row[] }>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const key = JSON.stringify([tenant, granularity, globalFrom, globalTo]);
  const rows = snapshot?.key === key ? snapshot.rows : [];
  useEffect(() => {
    if (scopeLoading || !globalFrom || !globalTo) return;
    let active = true;
    setLoading(true);
    setError("");
    api.analytics.retention(tenant, granularity, { from_ts: globalFrom, to_ts: globalTo })
      .then(rows => { if (active) setSnapshot({ key, rows }); })
      .catch(e => { if (active) setError(e instanceof Error ? e.message : "Could not load retention data."); })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [tenant, granularity, globalFrom, globalTo, scopeLoading, key, revision]);
  const refresh = () => setRevision(value => value + 1);
  return (
    <div>
      <PageHeader
        title={t("Retention Analysis")}
        description={t("Compare how cohorts return in later daily or weekly periods.")}
      />
      <Section title={t("Retention controls")} className="mt-6">
        <div className="flex flex-wrap gap-3 p-5">
          <Combobox
            value={tenant}
            onChange={setGlobalTenant}
            options={tenants.map((item) => ({ value: item.ID, label: item.Name }))}
            placeholder={t("Select tenant")}
          />
          <Combobox selectionOnly
            value={granularity}
            onChange={(value) => setGranularity(value as "daily" | "weekly")}
            options={[
              { value: "daily", label: t("Daily cohorts") },
              { value: "weekly", label: t("Weekly cohorts") },
            ]}
            placeholder={t("Granularity")}
          />
          <Button variant="secondary" onClick={refresh} loading={loading}>
            {t("Refresh")}
          </Button>
        </div>
      </Section>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <Section title={t("Retention matrix")} className="mt-6">
        <p className="px-5 pt-4 text-sm text-fg-muted">
          {t(granularity === "daily" ? "Daily cohorts" : "Weekly cohorts")} · {t("Sessions grouped by first activity in the selected time range.")}
        </p>
        <div className="overflow-x-auto">
          {loading && !rows.length ? (
            <p className="p-5 text-sm text-fg-muted">{t("Loading retention data…")}</p>
          ) : (
            <table className="w-full text-start text-sm" aria-label={t("Retention matrix")}>
              <caption className="sr-only">{t("Each percentage shows the share of cohort sessions active again after the indicated number of periods.")}</caption>
              <thead>
                <tr className="border-b border-border text-xs uppercase text-fg-muted">
                  <th scope="col" className="px-5 py-3">{t("Cohort")}</th>
                  <th scope="col" className="px-5 py-3">{t("Size")}</th>
                  {rows[0]?.retained_pct.map((_, index) => (
                    <th scope="col" key={index} className="px-5 py-3">
                      {index === 0 ? t("Initial") : `+${index.toLocaleString(language)}`}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.cohort_period} className="border-b border-border">
                    <th scope="row" className="px-5 py-3 text-start font-medium">{row.cohort_period}</th>
                    <td className="px-5 py-3">{row.cohort_size.toLocaleString(language)}</td>
                    {row.retained_pct.map((pct, index) => (
                      <td
                        key={index}
                        className="px-5 py-3"
                        title={`${(row.active_by_n[index] || 0).toLocaleString(language)} ${t("Active sessions")}`}
                      >
                        {formatRetention(pct, language)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {!loading && !rows.length && (
            <p className="p-5 text-sm text-fg-muted">{t("No retention data for this tenant.")}</p>
          )}
        </div>
      </Section>
    </div>
  );
}
