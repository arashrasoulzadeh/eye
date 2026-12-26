"use client";
import { PageHeader, Section, ControlInput } from "@/components/DesignSystem";
import { SmartSelect as ControlSelect } from "@/components/SmartSelect";

import { Button } from "@/components/Button";

import { useEffect, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import { StatCard } from "@/components/Card";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { translate, useLanguage } from "@/components/LanguageContext";
import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";

type Definition = {
  left_event: string;
  left_kind: string;
  right_event: string;
  right_kind: string;
  operation: string;
};
type Result = Awaited<ReturnType<typeof api.analytics.calculatedMetric>>;
type Saved = Awaited<ReturnType<typeof api.analytics.views>>[number];
const initial: Definition = {
  left_event: "",
  left_kind: "events",
  right_event: "",
  right_kind: "events",
  operation: "ratio",
};
const operations = [
  ["sum", "Sum"],
  ["difference", "Difference"],
  ["ratio", "Ratio"],
  ["percent", "Percentage"],
] as const;
const kinds = [
  ["events", "Event count"],
  ["sessions", "Distinct sessions"],
] as const;

function valid(d: Definition) {
  return (
    typeof d.left_event === "string" &&
    typeof d.right_event === "string" &&
    !!d.left_event.trim() &&
    !!d.right_event.trim() &&
    new TextEncoder().encode(d.left_event).length <= 1024 &&
    new TextEncoder().encode(d.right_event).length <= 1024 &&
    kinds.some(([key]) => key === d.left_kind) &&
    kinds.some(([key]) => key === d.right_kind) &&
    operations.some(([key]) => key === d.operation)
  );
}
function decode(query: string): Definition | null {
  try {
    const v = JSON.parse(query);
    if (!v || v.kind !== "calculated-metric-v1" || !valid(v)) return null;
    return {
      left_event: v.left_event,
      left_kind: v.left_kind,
      right_event: v.right_event,
      right_kind: v.right_kind,
      operation: v.operation,
    };
  } catch {
    return null;
  }
}

export default function CalculatedMetricsPage() {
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
        title={<>{t("Calculated metrics")}</>}
        description={<>{t("Combine two event or session counts into a reusable metric.")}</>}
      />
      <p className="text-xs text-fg-muted">{formatTimeRange(hours, language)}</p>
      {loading || !to ? (
        <p role="status">{t("Loading…")}</p>
      ) : !tenantId ? (
        <p>{t("Select a tenant to calculate metrics.")}</p>
      ) : (
        <MetricEditor key={tenantId} tenant={tenantId} from={from} to={to} />
      )}
    </div>
  );
}

function MetricEditor({ tenant, from, to }: { tenant: string; from: number; to: number }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [definition, setDefinition] = useState(initial);
  const [submitted, setSubmitted] = useState<Definition | null>(null);
  const [result, setResult] = useState<{ key: string; value?: Result; error?: boolean }>();
  const [savedResult, setSavedResult] = useState<{ revision: number; rows: Saved[]; error: boolean }>();
  const [revision, setRevision] = useState(0);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<Saved | null>(null);
  const [saveError, setSaveError] = useState("");
  const [runRevision, setRunRevision] = useState(0);
  const scopeValid = from >= 0 && to >= from && to - from <= 31 * 86400000;
  const key = JSON.stringify([tenant, from, to, submitted, runRevision]);
  useEffect(() => {
    if (!submitted || !scopeValid) return;
    const controller = new AbortController();
    let active = true;
    api.analytics.calculatedMetric(tenant, from, to, submitted, controller.signal).then(
      (value) => {
        if (active) setResult({ key, value });
      },
      () => {
        if (active) setResult({ key, error: true });
      },
    );
    return () => {
      active = false;
      controller.abort();
    };
  }, [tenant, from, to, submitted, scopeValid, key]);
  useEffect(() => {
    let active = true;
    api.analytics.views(tenant).then(
      (rows) => {
        if (active)
          setSavedResult({ revision, rows: rows.filter((row) => decode(row.query) !== null), error: false });
      },
      () => {
        if (active) setSavedResult({ revision, rows: [], error: true });
      },
    );
    return () => {
      active = false;
    };
  }, [tenant, revision]);
  function edit(field: keyof Definition, value: string) {
    setDefinition((old) => ({ ...old, [field]: value }));
    setSubmitted(null);
  }
  async function save() {
    if (!valid(definition) || !name.trim() || busy) return;
    setBusy(true);
    setSaveError("");
    try {
      await api.analytics.saveView(
        tenant,
        name.trim(),
        JSON.stringify({ kind: "calculated-metric-v1", ...definition }),
      );
      setName("");
      setRevision((n) => n + 1);
    } catch {
      setSaveError("Could not save calculated metric.");
    } finally {
      setBusy(false);
    }
  }
  async function remove(id: string) {
    if (busy) return;
    setBusy(true);
    setSaveError("");
    try {
      await api.analytics.deleteView(tenant, id);
      setRevision((n) => n + 1);
    } catch {
      setSaveError("Could not delete calculated metric.");
    } finally {
      setBusy(false);
    }
  }
  const currentSaved = savedResult?.revision === revision ? savedResult : undefined;
  const saved = currentSaved?.rows ?? [];
  const current = result?.key === key ? result : undefined;
  const format = (n: number) => n.toLocaleString(language, { maximumFractionDigits: 4 });
  return (
    <>
      <Section title={t("Metric definition")}>
        <div className="space-y-4 p-4">
          <div className="grid gap-4 sm:grid-cols-2">
            {(["left", "right"] as const).map((side) => (
              <fieldset key={side} className="min-w-0 space-y-2 rounded border border-border p-3">
                <legend className="px-1 text-sm font-medium">
                  {t(side === "left" ? "First operand" : "Second operand")}
                </legend>
                <label className="block text-sm">
                  {t("Event name")}
                  <ControlInput
                    value={definition[(side + "_event") as "left_event" | "right_event"]}
                    onChange={(e) => edit((side + "_event") as keyof Definition, e.target.value)}
                    maxLength={1024}
                    className="mt-1 block w-full rounded border border-border bg-surface px-2 py-2"
                  />
                </label>
                <label className="block text-sm">
                  {t("Count type")}
                  <ControlSelect
                    value={definition[(side + "_kind") as "left_kind" | "right_kind"]}
                    onChange={(e) => edit((side + "_kind") as keyof Definition, e.target.value)}
                    className="mt-1 block w-full rounded border border-border bg-surface px-2 py-2"
                  >
                    {kinds.map(([key, label]) => (
                      <option key={key} value={key}>
                        {t(label)}
                      </option>
                    ))}
                  </ControlSelect>
                </label>
              </fieldset>
            ))}
          </div>
          <label className="block text-sm">
            {t("Formula operation")}
            <ControlSelect
              value={definition.operation}
              onChange={(e) => edit("operation", e.target.value)}
              className="mt-1 block w-full rounded border border-border bg-surface px-2 py-2"
            >
              {operations.map(([key, label]) => (
                <option key={key} value={key}>
                  {t(label)}
                </option>
              ))}
            </ControlSelect>
          </label>
          <p className="text-xs text-fg-muted">
            {t(
              "Counts include retained, nonaggregated events only. A ratio is not a funnel conversion rate.",
            )}
          </p>
          {!scopeValid && <p role="alert">{t("Metrics require a time range of at most 31 days.")}</p>}
          <Button
            variant="primary"
            type="button"
            disabled={!valid(definition) || !scopeValid}
            onClick={() => {
              setSubmitted({ ...definition });
              setRunRevision((n) => n + 1);
            }}
            className="rounded bg-accent px-3 py-2 text-sm text-accent-fg disabled:opacity-50"
          >
            {t("Calculate metric")}
          </Button>
          {submitted &&
            scopeValid &&
            (current?.error ? (
              <p role="alert">{t("Could not calculate metric.")}</p>
            ) : !current?.value ? (
              <p role="status">{t("Loading…")}</p>
            ) : (
              <div className="grid gap-3 sm:grid-cols-3">
                <StatCard label={t("First operand")} value={format(current.value.left)} />
                <StatCard label={t("Second operand")} value={format(current.value.right)} />
                <StatCard
                  label={t("Calculated value")}
                  value={
                    current.value.value === null
                      ? t("Undefined (zero denominator)")
                      : format(current.value.value) + (submitted.operation === "percent" ? "%" : "")
                  }
                />
              </div>
            ))}
        </div>
      </Section>
      <Section title={t("Saved calculated metrics")}>
        <div className="space-y-3 p-4">
          <label className="block text-sm">
            {t("Metric name")}
            <ControlInput
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={100}
              className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2"
            />
          </label>
          <button
            type="button"
            disabled={!valid(definition) || !name.trim() || busy}
            onClick={() => void save()}
            className="rounded border border-border px-3 py-2 text-sm disabled:opacity-50"
          >
            {t("Save metric")}
          </button>
          {saveError && <p role="alert">{t(saveError)}</p>}
          {!currentSaved ? (
            <p role="status">{t("Loading saved metrics…")}</p>
          ) : currentSaved.error ? (
            <div className="space-y-2">
              <p role="alert">{t("Could not load saved metrics.")}</p>
              <button
                type="button"
                className="rounded border border-border px-3 py-2 text-sm"
                onClick={() => setRevision((n) => n + 1)}
              >
                {t("Retry loading saved metrics")}
              </button>
            </div>
          ) : saved.length === 0 ? (
            <p role="status">{t("No saved calculated metrics.")}</p>
          ) : null}
          <ul className="divide-y divide-border">
            {saved.map((row) => (
              <li key={row.id} className="flex flex-wrap justify-between gap-2 py-2 text-sm">
                <button
                  type="button"
                  className="text-accent"
                  onClick={() => {
                    const d = decode(row.query);
                    if (d) {
                      setDefinition(d);
                      setSubmitted(d);
                      setRunRevision((n) => n + 1);
                    }
                  }}
                >
                  <bdi>{row.name}</bdi>
                </button>
                <button
                  type="button"
                  disabled={busy}
                  className="text-danger disabled:opacity-50"
                  aria-label={`${t("Delete")}: ${row.name}`}
                  onClick={() => setPendingDelete(row)}
                >
                  {t("Delete")}
                </button>
              </li>
            ))}
          </ul>
        </div>
      </Section>
      <ConfirmDialog
        open={pendingDelete !== null}
        title="Delete this saved metric?"
        description={pendingDelete ? `${t("Metric name")}: ${pendingDelete.name}` : undefined}
        confirmLabel="Delete"
        danger
        onCancel={() => setPendingDelete(null)}
        onConfirm={() => {
          if (!pendingDelete || busy) return;
          const id = pendingDelete.id;
          setPendingDelete(null);
          void remove(id);
        }}
      />
    </>
  );
}
