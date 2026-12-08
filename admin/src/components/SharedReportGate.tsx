"use client";

import { useEffect, useState, type ReactNode } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import { sharedReportPath, type SharedReportTarget } from "@/lib/shared-report";
import { translate, useLanguage } from "./LanguageContext";
import { useTenant } from "./TenantContext";

export function SharedReportGate({ target, renderReport }: {
  target: SharedReportTarget;
  renderReport: (query: string) => ReactNode;
}) {
  const { tenantId, tenants, loading, setTenantId } = useTenant();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const targetTenant = target.kind === "report" ? target.tenantId : "";
  const reportId = target.kind === "report" ? target.reportId : "";
  const allowed = !!targetTenant && tenants.some(tenant => tenant.ID === targetTenant);
  const matching = !loading && allowed && tenantId === targetTenant;
  const key = JSON.stringify([targetTenant, reportId]);
  const [state, setState] = useState<{ key: string; query?: string; error?: boolean }>();

  useEffect(() => {
    if (!matching || !reportId) return;
    let active = true;
    const controller = new AbortController();
    api.analytics.view(targetTenant, reportId, controller.signal).then(report => {
      if (!active) return;
      try {
        if (!report || report.id !== reportId || report.tenant_id !== targetTenant ||
            JSON.parse(report.query)?.kind !== "guided-report-v1") throw Error();
        setState({ key, query: report.query });
      } catch { setState({ key, error: true }); }
    }, () => { if (active) setState({ key, error: true }); });
    return () => { active = false; controller.abort(); };
  }, [matching, reportId, targetTenant, key]);

  if (target.kind === "none") return null;
  const back = <Link href="/analytics" className="text-sm text-accent">{t("Back to analytics")}</Link>;
  if (target.kind === "invalid") return <div className="space-y-3"><p role="alert">{t("Invalid report link.")}</p>{back}</div>;
  if (loading) return <p role="status">{t("Loading shared report…")}</p>;
  if (!allowed) return <div className="space-y-3"><p role="alert">{t("Shared report unavailable.")}</p>{back}</div>;
  if (!matching) return <div className="space-y-3">
    <p>{t("Select the report tenant before opening this link.")}</p>
    <p className="font-medium"><bdi>{tenants.find(tenant => tenant.ID === targetTenant)?.Name}</bdi></p>
    <button type="button" className="rounded bg-accent px-3 py-2 text-sm text-accent-fg"
      onClick={() => setTenantId(targetTenant)}>{t("Switch to report tenant")}</button>
    <div>{back}</div>
  </div>;
  const current = state?.key === key ? state : undefined;
  if (current?.error) return <div className="space-y-3"><p role="alert">{t("Shared report unavailable.")}</p>{back}</div>;
  if (!current?.query) return <p role="status">{t("Loading shared report…")}</p>;
  return <div className="space-y-3">{back}{renderReport(current.query)}</div>;
}

export function SavedReportShare({ tenantId, reportId, disabled }: { tenantId: string; reportId: string; disabled?: boolean }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [status, setStatus] = useState("");
  async function copy() {
    setStatus("");
    try {
      await navigator.clipboard.writeText(new URL(sharedReportPath(tenantId, reportId), window.location.origin).href);
      setStatus("Report link copied.");
    } catch { setStatus("Could not copy report link."); }
  }
  return <span className="inline-flex flex-wrap items-center gap-2">
    <button type="button" disabled={disabled || !tenantId || !reportId} className="text-accent disabled:opacity-50"
      onClick={() => void copy()}>{t("Copy report link")}</button>
    {status && <span role="status" className="text-xs text-fg-muted">{t(status)}</span>}
  </span>;
}
