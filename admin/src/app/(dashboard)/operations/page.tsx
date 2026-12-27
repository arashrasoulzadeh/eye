"use client";
import { Section, ControlInput, PageHeader, Button, Combobox } from "@/components/DesignSystem";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { operationSummary, type OperationPanel } from "@/lib/operations-summary";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api, Tenant, ApiError } from "@/lib/api";

import { useTenant } from "@/components/TenantContext";

const destinations: Record<OperationPanel, string> = {
  flags: "/feature-flags", aggregations: "/aggregations", anomalies: "/anomalies",
  deadLetters: "/dead-letters", audit: "/audit-log",
};
function SummaryRows({ panel, values, unavailable, loading }: { panel: OperationPanel; values: unknown[]; unavailable: boolean; loading: boolean }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  return <div className="divide-y divide-border">
    {loading || unavailable || values.length === 0 ? <p className="p-4 text-sm text-fg-muted">
      {t(loading ? "Loading…" : unavailable ? "Panel unavailable. Refresh to retry." : "No recent records match the current scope.")}
    </p> :
      values.map((value, index) => {
        const summary = operationSummary(panel, value);
        return <div key={index} className="flex items-center justify-between gap-3 px-4 py-3 text-sm">
          <span className="min-w-0 break-all font-medium">{summary.title}</span>
          <span className="min-w-0 break-all text-fg-muted">{t(summary.detail)}</span>
        </div>;
      })}
    <div className="px-4 py-3"><Link className="text-sm text-accent" href={destinations[panel]}>{t("Open page")}</Link></div>
  </div>;
}

export default function OperationsPage() {
  const { tenantId: globalTenant } = useTenant();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const generation = useRef(0);
  const [loadedTenant, setLoadedTenant] = useState("");
  const [failed, setFailed] = useState<OperationPanel[]>([]);
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantId] = useState("");
  useEffect(() => {
    if (globalTenant && globalTenant !== tenantId) setTenantId(globalTenant);
  }, [globalTenant, tenantId]);
  const [flags, setFlags] = useState<unknown[]>([]),
    [aggregations, setAggregations] = useState<unknown[]>([]),
    [anomalies, setAnomalies] = useState<unknown[]>([]),
    [audit, setAudit] = useState<unknown[]>([]),
    [deadLetters, setDeadLetters] = useState<unknown[]>([]);
  const [flagKey, setFlagKey] = useState(""),
    [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(""),
    [error, setError] = useState("");
  const load = useCallback(async () => {
    if (!tenantId) return;
    const request = ++generation.current;
    setLoading(true);
    setError("");
    setFailed([]);
    setLoadedTenant(tenantId);
    setFlags([]); setAggregations([]); setAnomalies([]); setAudit([]); setDeadLetters([]);
    const results = await Promise.allSettled([
      api.operations.flagsPage(tenantId, { limit: 5 }),
      api.operations.aggregationsPage(tenantId, { limit: 5 }),
      api.operations.anomaliesPage({ limit: 5 }),
      api.operations.auditLogPage({ limit: 5 }),
      api.operations.deadLetters({ limit: 5 }),
    ]);
    if (request !== generation.current) return;
    if (results[0].status === "fulfilled") setFlags(results[0].value.items);
    if (results[1].status === "fulfilled") setAggregations(results[1].value.items);
    if (results[2].status === "fulfilled") setAnomalies(results[2].value.items);
    if (results[3].status === "fulfilled") setAudit(results[3].value.items);
    if (results[4].status === "fulfilled") setDeadLetters(results[4].value.items);
    const panels: OperationPanel[] = ["flags", "aggregations", "anomalies", "audit", "deadLetters"];
    setFailed(panels.filter((_, index) => results[index].status === "rejected"));
    setLoading(false);
  }, [tenantId]);
  useEffect(() => {
    api.tenants
      .list()
      .then((list) => {
        setTenants(list);
        if (list[0]) setTenantId(list[0].ID);
      })
      .catch((e) => setError(e instanceof ApiError ? e.message : "Failed to load tenants"));
  }, []);
  useEffect(() => {
    void load();
    const requests = generation;
    return () => { requests.current++; };
  }, [load]);
  async function setFlag() {
    if (!tenantId || !flagKey.trim()) return;
    setBusy("flag");
    setError("");
    try {
      await api.operations.setFlag(tenantId, flagKey.trim(), true);
      setFlagKey("");
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to enable feature flag");
    } finally {
      setBusy("");
    }
  }
  async function refreshAggregations() {
    setBusy("aggregations");
    setError("");
    try {
      await api.operations.refreshAggregations(tenantId);
      await load();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : "Failed to refresh aggregations");
    } finally {
      setBusy("");
    }
  }
  return (
    <div>
      <div className="flex flex-wrap items-end justify-between gap-4">
        <PageHeader
          title={<>Operations</>}
          description={
            <>
              {t("Tenant panels show flags and aggregations. Workspace panels show anomalies, dead letters and audit records. Each panel loads up to five records.")}
            </>
          }
        />
        <div className="flex gap-2">
          <Combobox
            value={tenantId}
            onChange={setTenantId}
            options={tenants.map((t) => ({ value: t.ID, label: t.Name }))}
            placeholder="Select tenant"
          />
          <Button variant="secondary" onClick={() => void load()} loading={loading}>
            Refresh
          </Button>
        </div>
      </div>
      {failed.length > 0 && <p role="alert" className="mt-4 text-sm text-danger">{t("Some panels could not be loaded. Refresh to retry.")}</p>}
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <div className="mt-6 grid gap-6 lg:grid-cols-2">
        <Section title={`${t("Feature flags")} · ${t("Tenant scope")} (${flags.length})`}>
          <div className="flex gap-2 p-4">
            <ControlInput
              value={flagKey}
              onChange={(e) => setFlagKey(e.target.value)}
              placeholder="flag.key"
              className="min-w-0 flex-1 rounded border border-border bg-surface px-3 py-2 text-sm"
            />
            <Button onClick={() => void setFlag()} loading={busy === "flag"}>
              Enable
            </Button>
          </div>
          <SummaryRows panel="flags" unavailable={failed.includes("flags")} loading={loading || loadedTenant !== tenantId} values={loadedTenant === tenantId ? flags : []} />
        </Section>
        <Section
          title={`${t("Aggregations")} · ${t("Tenant scope")} (${aggregations.length})`}
          action={
            <Button
              variant="secondary"
              onClick={() => void refreshAggregations()}
              loading={busy === "aggregations"}
              disabled={!tenantId}
            >
              Refresh materialized
            </Button>
          }
        >
          <SummaryRows panel="aggregations" unavailable={failed.includes("aggregations")} loading={loading || loadedTenant !== tenantId} values={loadedTenant === tenantId ? aggregations : []} />
        </Section>
        <Section title={`${t("Anomalies")} · ${t("Workspace scope")} (${anomalies.length})`}>
          <SummaryRows panel="anomalies" unavailable={failed.includes("anomalies")} loading={loading || loadedTenant !== tenantId} values={loadedTenant === tenantId ? anomalies : []} />
        </Section>
        <Section title={`${t("Webhook dead letters")} · ${t("Workspace scope")} (${deadLetters.length})`}>
          <SummaryRows panel="deadLetters" unavailable={failed.includes("deadLetters")} loading={loading || loadedTenant !== tenantId} values={loadedTenant === tenantId ? deadLetters : []} />
        </Section>
        <Section title={`${t("Audit log")} · ${t("Workspace scope")} (${audit.length})`} className="lg:col-span-2">
          <SummaryRows panel="audit" unavailable={failed.includes("audit")} loading={loading || loadedTenant !== tenantId} values={loadedTenant === tenantId ? audit : []} />
        </Section>
      </div>
    </div>
  );
}
