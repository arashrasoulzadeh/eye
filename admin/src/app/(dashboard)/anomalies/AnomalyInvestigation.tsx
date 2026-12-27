"use client";

import Link from "next/link";
import { translate, useLanguage } from "@/components/LanguageContext";
import { readAnomalyEvidence } from "@/lib/anomaly-evidence";

function utc(bucket: number) {
  return new Date(bucket * 1000).toISOString().replace(".000Z", "Z");
}

export function AnomalyInvestigation({ count, evidence, tenant, event }: { count: number; evidence?: unknown; tenant?: string; event?: string }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const result = readAnomalyEvidence(evidence, count);
  if (!result) return <span className="text-xs text-fg-muted">{t("Investigation evidence unavailable.")}</span>;

  const mean = result.baseline.reduce((sum, sample) => sum + sample.count, 0) / result.baseline.length;
  const eventLink = tenant && event && result.baseline[0].bucket > 0
    ? "/events?" + new URLSearchParams({
        tenant_id: tenant, event_name: event,
        from_ts: String(result.baseline[0].bucket * 1000), to_ts: String(result.latest.bucket * 1000),
      })
    : null;
  const flat = result.baseline.every(sample => sample.count === result.baseline[0].count);
  return (
    <details className="min-w-[220px] max-w-md text-xs">
      <summary className="cursor-pointer font-medium text-accent">{t("Investigation evidence")}</summary>
      <dl className="mt-2 space-y-1">
        <div className="flex flex-wrap justify-between gap-2"><dt>{t("Observed count")}</dt><dd className="font-semibold">{result.latest.count.toLocaleString(language)}</dd></div>
        <div className="flex flex-wrap justify-between gap-2"><dt>{t("Baseline mean")}</dt><dd>{mean.toLocaleString(language, { maximumFractionDigits: 2 })}</dd></div>
        <div className="flex flex-wrap justify-between gap-2"><dt>{t("Z-score threshold")}</dt><dd>{result.threshold.toLocaleString(language)}</dd></div>
      </dl>
      {flat && <p className="mt-2 text-fg-muted">{t("Flat baseline: any change is flagged by the current detector.")}</p>}
      <p className="mt-2 font-medium">{t("Aggregate snapshot times (UTC)")}</p>
      <ul className="mt-1 space-y-1 text-fg-muted">
        {result.baseline.map(sample => <li key={sample.bucket} className="flex flex-wrap justify-between gap-2"><code dir="ltr">{utc(sample.bucket)}</code><span>{sample.count.toLocaleString(language)}</span></li>)}
        <li className="border-t border-border pt-1"><span className="font-medium">{t("Latest snapshot")}</span>{" "}<code dir="ltr">{utc(result.latest.bucket)}</code></li>
      </ul>
      <p className="mt-3 font-medium">{t("Suggested investigation")}</p>
      <p className="mt-1">{t(result.direction === "increase"
        ? "Check traffic changes and recently added or duplicated instrumentation."
        : "Check SDK delivery, collector health and disabled instrumentation.")}</p>
      <p className="mt-1 text-fg-muted">{t("Suggested checks are hypotheses, not confirmed causes or confidence probabilities.")}</p>
      {tenant && result.peers && <div className="mt-3">
        <p className="font-medium">{t("Other unusual events in the same snapshot")}</p>
        <ul className="space-y-1">
          {result.peers.filter(peer => peer.event_name !== event).map(peer => <li key={peer.event_name}>
            <Link className="text-accent underline" href={"/events?" + new URLSearchParams({
              tenant_id: tenant, event_name: peer.event_name,
              from_ts: String(result.baseline[0].bucket * 1000), to_ts: String(result.latest.bucket * 1000),
            })}><bdi>{peer.event_name}</bdi></Link>
            {" · "}{t(peer.direction === "increase" ? "Increase" : "Decrease")} · {peer.z_score.toLocaleString(language, { maximumFractionDigits: 2 })}
          </li>)}
        </ul>
      </div>}
      {eventLink && <Link className="mt-2 inline-block text-accent underline" href={eventLink}>{t("Browse matching events")}</Link>}
    </details>
  );
}
