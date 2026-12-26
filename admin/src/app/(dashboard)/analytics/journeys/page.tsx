"use client";
import { PageHeader, Section, Notice } from "@/components/DesignSystem";

import { useEffect, useState } from "react";
import Link from "next/link";
import { api, ApiError } from "@/lib/api";
import { StatCard } from "@/components/Card";
import { translate, useLanguage } from "@/components/LanguageContext";
import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";

type Result = Awaited<ReturnType<typeof api.analytics.journeys>>;
const MAX_PREFIX = 7;

export default function JourneyPage() {
  const { tenantId, loading } = useTenant();
  const { from, to, hours } = useTimeRange();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  return (
    <div className="space-y-4">
      <Link href="/analytics" className="text-sm text-accent">
        {t("Analytics")}
      </Link>
      <PageHeader
        title={<>{t("Session journeys")}</>}
        description={<>{t("Explore the next observed event along each session path.")}</>}
      />
      <p className="text-xs text-fg-muted">{formatTimeRange(hours, language)}</p>
      {loading || !to ? (
        <p role="status">{t("Loading journeys…")}</p>
      ) : !tenantId ? (
        <p>{t("Select a tenant to explore journeys.")}</p>
      ) : (
        <JourneyExplorer key={tenantId + ":" + hours} tenant={tenantId} from={from} to={to} />
      )}
    </div>
  );
}

function JourneyExplorer({ tenant, from, to }: { tenant: string; from: number; to: number }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [prefix, setPrefix] = useState<string[]>([]);
  const [state, setState] = useState<{ key: string; result?: Result; error?: string }>();
  const [revision, setRevision] = useState(0);
  const key = JSON.stringify([tenant, from, to, prefix, revision]);
  const tooWide = from < 0 || to < from || to - from > 31 * 86400000;
  useEffect(() => {
    if (tooWide) return;
    const controller = new AbortController();
    let active = true;
    api.analytics.journeys(tenant, from, to, prefix, controller.signal).then(
      (result) => {
        if (active) setState({ key, result });
      },
      (error) => {
        if (active)
          setState({
            key,
            error:
              error instanceof ApiError && error.status === 422
                ? "Too many events. Select a shorter time range."
                : "Could not load journeys.",
          });
      },
    );
    return () => {
      active = false;
      controller.abort();
    };
  }, [tenant, from, to, prefix, key, tooWide]);

  const current = state?.key === key ? state : undefined;
  const result = current?.result;
  const count = (n: number) => n.toLocaleString(language);
  const percent = (n: number) =>
    new Intl.NumberFormat(language, { style: "percent", maximumFractionDigits: 1 }).format(
      result?.sessions ? n / result.sessions : 0,
    );

  return (
    <Section
      title={t("Explore paths")}
      action={
        <button type="button" className="text-sm text-accent" onClick={() => setRevision((n) => n + 1)}>
          {t("Refresh")}
        </button>
      }
    >
      <div className="space-y-4 p-4">
        <nav aria-label={t("Selected path")} className="flex flex-wrap items-center gap-2 text-sm">
          <button
            type="button"
            className="rounded border border-border px-3 py-1 text-accent"
            onClick={() => setPrefix([])}
          >
            {t("Start of observed session")}
          </button>
          {prefix.map((step, index) => (
            <button
              key={index}
              type="button"
              aria-current={index === prefix.length - 1 ? "step" : undefined}
              className="max-w-full break-all rounded border border-border px-3 py-1 text-accent"
              onClick={() => setPrefix(prefix.slice(0, index + 1))}
            >
              <bdi>{step}</bdi>
            </button>
          ))}
        </nav>
        <p className="text-xs text-fg-muted">
          {t("Paths use events inside the selected time range; an ending is not proof of abandonment.")}
        </p>
        {tooWide ? (
          <p role="alert">{t("Select a time range of at most 31 days.")}</p>
        ) : current?.error ? (
          <Notice tone="danger">{t(current.error)}</Notice>
        ) : !result ? (
          <p role="status">{t("Loading journeys…")}</p>
        ) : (
          <>
            <div className="grid gap-3 sm:grid-cols-2">
              <StatCard label={t("Matching sessions")} value={count(result.sessions)} />
              <StatCard
                label={t("No later observed event")}
                value={count(result.ended)}
                hint={percent(result.ended)}
              />
            </div>
            {result.sessions === 0 && <p>{t("No matching session paths.")}</p>}
            {prefix.length >= MAX_PREFIX && (
              <p className="text-xs text-fg-muted">{t("Path depth limit reached.")}</p>
            )}
            <ul className="divide-y divide-border">
              {result.branches.map((branch) => (
                <li key={branch.event_name} className="py-2">
                  <button
                    type="button"
                    disabled={prefix.length >= MAX_PREFIX}
                    onClick={() => setPrefix([...prefix, branch.event_name])}
                    className="block w-full rounded p-2 text-start hover:bg-surface-2 disabled:opacity-70"
                  >
                    <span className="flex flex-wrap justify-between gap-2 text-sm">
                      <bdi className="break-all font-medium">{branch.event_name}</bdi>
                      <span className="tabular-nums">
                        {count(branch.sessions)} · {percent(branch.sessions)}
                      </span>
                    </span>
                    <span aria-hidden="true" className="mt-2 block h-2 rounded bg-surface-2">
                      <span
                        className="block h-2 rounded bg-accent"
                        style={{ width: (branch.sessions / Math.max(1, result.sessions)) * 100 + "%" }}
                      />
                    </span>
                  </button>
                </li>
              ))}
            </ul>
            {result.other > 0 && (
              <p className="text-sm">
                {t("Other next events")}: {count(result.other)} · {percent(result.other)}
              </p>
            )}
          </>
        )}
      </div>
    </Section>
  );
}
