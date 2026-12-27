"use client";

import { ControlInput, Combobox, SmartSelect as ControlSelect } from "@/components/DesignSystem";
import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { Card, CardHeader } from "./DesignSystem";
import { translate, useLanguage } from "./LanguageContext";
import { useTimeRange } from "./TimeRangeContext";

type Condition = { event: string; min_count: number; max_count?: number };

type Props = { tenantId: string; onSaved?: () => void };
export function AdvancedCohortPreview({ tenantId, onSaved }: Props) {
  return <Preview key={tenantId} tenantId={tenantId} onSaved={onSaved} />;
}
function Preview({ tenantId, onSaved }: Props) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const { from, to } = useTimeRange();
  const [conditions, setConditions] = useState<Condition[]>([{ event: "", min_count: 1 }]);
  const [name, setName] = useState("");
  const [saving, setSaving] = useState(false);
  const [saveStatus, setSaveStatus] = useState<{ key: string; error?: boolean }>();
  const [mode, setMode] = useState<"all" | "any">("all");
  const [state, setState] = useState<{ key: string; count?: number; error?: boolean; busy?: boolean }>();
  const controller = useRef<AbortController | null>(null);
  const key = JSON.stringify([tenantId, from, to, mode, conditions]);
  useEffect(
    () => () => {
      controller.current?.abort();
    },
    [key],
  );
  const scoped = !!tenantId && to > 0 && from >= 0 && to >= from && to - from <= 31 * 86400000;
  const valid =
    scoped &&
    conditions.every(
      (c) =>
        !!c.event.trim() &&
        new TextEncoder().encode(c.event).length <= 1024 &&
        Number.isInteger(c.min_count) &&
        c.min_count >= 1 &&
        c.min_count <= 100000 &&
        (c.max_count === undefined || (Number.isInteger(c.max_count) && c.max_count >= c.min_count && c.max_count <= 100000)),
    ) &&
    new Set(conditions.map((c) => c.event)).size === conditions.length;
  const current = state?.key === key ? state : undefined;
  function edit(index: number, changes: Partial<Condition>) {
    setConditions((old) => old.map((c, i) => (i === index ? { ...c, ...changes } : c)));
  }
  async function run() {
    if (!valid || current?.busy) return;
    controller.current?.abort();
    const request = new AbortController();
    controller.current = request;
    setState({ key, busy: true });
    try {
      const result = await api.cohorts.preview(tenantId, from, to, mode, conditions, request.signal);
      if (!request.signal.aborted) {
        if (!Number.isSafeInteger(result.sessions) || result.sessions < 0) throw Error();
        setState({ key, count: result.sessions });
      }
    } catch {
      if (!request.signal.aborted) setState({ key, error: true });
    }
  }
  async function save() {
    if (!valid || !name.trim() || Array.from(name.trim()).length > 100 || saving) return;
    setSaving(true);
    setSaveStatus(undefined);
    try {
      await api.cohorts.createAdvanced(tenantId, name.trim(), {
        version: conditions.some(condition => condition.max_count !== undefined) ? 2 : 1,
        from_ts: from,
        to_ts: to,
        mode,
        conditions,
      });
      setName("");
      setSaveStatus({ key });
      onSaved?.();
    } catch {
      setSaveStatus({ key, error: true });
    } finally {
      setSaving(false);
    }
  }
  return (
    <Card className="mt-6">
      <CardHeader title={t("Advanced cohort preview")} />
      <form
        className="space-y-4 p-5 text-sm"
        onSubmit={(e) => {
          e.preventDefault();
          void run();
        }}
      >
        <p className="text-fg-muted">
          {t(
            "Combine up to five event-count conditions. Previewing does not modify membership; saving keeps the current time bounds.",
          )}
        </p>
        <label className="block">
          {t("Match conditions")}
          <ControlSelect
            value={mode}
            onChange={(e) => setMode(e.target.value === "any" ? "any" : "all")}
            className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2"
          >
            <option value="all">{t("All conditions (AND)")}</option>
            <option value="any">{t("Any condition (OR)")}</option>
          </ControlSelect>
        </label>
        {conditions.map((c, i) => (
          <fieldset key={i} className="grid min-w-0 gap-2 rounded border border-border p-3 sm:grid-cols-2">
            <legend className="px-1">
              {t("Event condition")} {i + 1}
            </legend>
            <label className="min-w-0">
              {t("Event name")}
              <CohortEventInput tenant={tenantId} value={c.event} onChange={event => edit(i, { event })} />
            </label>
            <label>
              {t("Min count")}
              <ControlInput
                type="number"
                min={1}
                max={100000}
                value={Number.isNaN(c.min_count) ? "" : c.min_count}
                onChange={(e) => edit(i, { min_count: e.target.valueAsNumber })}
                className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2"
              />
            </label>
            <label>
              {t("Maximum count (optional)")}
              <ControlInput type="number" min={c.min_count} max={100000}
                value={c.max_count === undefined || Number.isNaN(c.max_count) ? "" : c.max_count}
                onChange={e => edit(i, { max_count: e.target.value === "" ? undefined : e.target.valueAsNumber })}
                className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2" />
            </label>
            {conditions.length > 1 && (
              <button
                type="button"
                className="text-start text-danger"
                onClick={() => setConditions((old) => old.filter((_, index) => index !== i))}
              >
                {t("Remove event condition")} {i + 1}
              </button>
            )}
          </fieldset>
        ))}
        <div className="flex flex-wrap gap-3">
          <button
            type="button"
            disabled={conditions.length >= 5}
            onClick={() => setConditions((old) => [...old, { event: "", min_count: 1 }])}
            className="rounded border border-border px-3 py-2 disabled:opacity-50"
          >
            {t("Add event condition")}
          </button>
          <button
            type="submit"
            disabled={!valid || current?.busy}
            className="rounded bg-accent px-3 py-2 text-accent-fg disabled:opacity-50"
          >
            {t("Preview matching sessions")}
          </button>
        </div>
        <label className="block">
          {t("Advanced cohort name")}
          <ControlInput
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={100}
            className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2"
          />
        </label>
        <button
          type="button"
          disabled={!valid || !name.trim() || saving}
          onClick={() => void save()}
          className="rounded border border-border px-3 py-2 disabled:opacity-50"
        >
          {t("Save advanced cohort")}
        </button>
        {saveStatus?.key === key && (
          <p role={saveStatus.error ? "alert" : "status"}>
            {t(saveStatus.error ? "Could not save advanced cohort." : "Advanced cohort saved.")}
          </p>
        )}
        <p className="text-xs text-fg-muted">
          {t(
            "Saved rules use a fixed time window and are recomputed by the existing cohort refresh job. They do not follow the global time range.",
          )}
        </p>
        {!scoped && (
          <p role="status">{t("Cohort preview requires a tenant and a time range of at most 31 days.")}</p>
        )}
        {current?.busy && <p role="status">{t("Calculating cohort preview…")}</p>}
        {current?.error && <p role="alert">{t("Cohort preview unavailable.")}</p>}
        {current?.count !== undefined && (
          <p role="status">
            {t("Matching session count")}: {current.count.toLocaleString(language)}
          </p>
        )}
        <p className="text-xs text-fg-muted">
          {t(
            "Only retained raw events with nonempty session IDs are counted. Conditions do not require a particular event order.",
          )}
        </p>
      </form>
    </Card>
  );
}

function CohortEventInput({ tenant, value, onChange }: { tenant: string; value: string; onChange: (value: string) => void }) {
  const [options, setOptions] = useState<{ value: string }[]>([]);
  useEffect(() => {
    let active = true;
    const timer = window.setTimeout(() => {
      if (tenant) api.eventOptions(tenant, value).then(rows => {
        if (active) setOptions(rows.map(row => ({ value: row.value })));
      }, () => { if (active) setOptions([]); });
    }, 200);
    return () => { active = false; window.clearTimeout(timer); };
  }, [tenant, value]);
  return <Combobox value={value} onChange={onChange} options={options} />;
}
