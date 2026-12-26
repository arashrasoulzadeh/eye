"use client";
import { Section, PageHeader, StatCard, Button, Badge } from "@/components/DesignSystem";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import { translate, useLanguage } from "@/components/LanguageContext";

export default function SLOPage() {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [data, setData] = useState<Awaited<ReturnType<typeof api.slo>> | null>(null),
    [loading, setLoading] = useState(true),
    [error, setError] = useState("");
  const load = useCallback(async () => {
    setLoading(true);
    try {
      setData(await api.slo());
      setError("");
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to load SLO data");
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  return (
    <div>
      <div className="flex items-end justify-between gap-4">
        <PageHeader
          title={t("SLO & Error Budget")}
          description={
            <>
              {t("Process availability since the API started. Use Prometheus for historical windows.")}
            </>
          }
        />
        <Button variant="secondary" onClick={() => void load()} loading={loading}>
          {t("Refresh")}
        </Button>
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      {data && (
        <>
          <div className="mt-6 grid gap-4 md:grid-cols-4">
            <StatCard
              label={t("Availability")}
              value={data.requests ? `${(data.availability * 100).toFixed(3)}%` : "—"}
              hint={`${t("Target")} ${(data.target * 100).toFixed(2)}%`}
            />
            <StatCard label={t("Requests")} value={data.requests.toLocaleString(language)} />
            <StatCard label={t("5xx errors")} value={data.errors.toLocaleString(language)} />
            <StatCard
              label={t("Budget remaining")}
              value={data.error_budget_remaining.toLocaleString(language, { maximumFractionDigits: 2 })}
              hint={`${t("Allowed failed requests")}: ${data.error_budget.toLocaleString(language, { maximumFractionDigits: 2 })}`}
            />
          </div>
          <Section title={t("Current status")} className="mt-6">
            <div className="flex items-center justify-between p-5">
              <div>
                <p className="font-medium text-fg">{t("Availability objective")}</p>
                <p className="text-sm text-fg-muted">
                  {t("Server errors")}: {data.errors.toLocaleString(language)} · {t("Requests")}: {data.requests.toLocaleString(language)}
                </p>
              </div>
              <Badge tone={data.within_slo ? "success" : "danger"}>
                {t(!data.requests ? "No requests yet" : data.within_slo ? "Within SLO" : "Burned through budget")}
              </Badge>
            </div>
          </Section>
        </>
      )}
    </div>
  );
}
