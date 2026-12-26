"use client";

import { useCallback, useEffect, useState, type ReactNode } from "react";
import { api } from "@/lib/api";
import { Button } from "./Button";
import { ControlInput, ControlSelect, Notice, Section } from "./DesignSystem";
import { DataTable, type Column } from "./DataTable";
import { JsonView } from "./JsonView";
import { useConfirm } from "./useConfirm";
import { translate, useLanguage } from "./LanguageContext";

const service = api.intelligence;

function useText() {
  const { language } = useLanguage();
  return (value: string) => translate(value, language);
}

function useResource<T>(load: () => Promise<T>) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(true);
  const [revision, setRevision] = useState(0);
  const reload = useCallback(() => setRevision((value) => value + 1), []);
  useEffect(() => {
    let active = true;
    setLoading(true);
    setError(false);
    load().then((value) => { if (active) setData(value); })
      .catch(() => { if (active) setError(true); })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [load, revision]);
  return { data, error, loading, reload };
}

function Resource<T>({ resource, children }: {
  resource: ReturnType<typeof useResource<T>>;
  children: (data: T) => ReactNode;
}) {
  const t = useText();
  return <>
    {resource.error && <Notice tone="danger" action={<Button variant="secondary" onClick={resource.reload}>{t("Retry")}</Button>}>{t("Intelligence data unavailable.")}</Notice>}
    {resource.data === undefined && resource.loading ? <p role="status">{t("Loading…")}</p> :
      resource.data !== undefined ? children(resource.data) : null}
  </>;
}

function useActions() {
  const { confirm, confirmation } = useConfirm();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [failed, setFailed] = useState(false);
  const t = useText();
  async function run(action: () => Promise<unknown>, refresh: () => void, warning?: string) {
    if (busy || (warning && !await confirm({ title: warning, confirmLabel: "Confirm", danger: true }))) return;
    setBusy(true);
    setMessage("");
    setFailed(false);
    try {
      await action();
      setMessage("Action completed.");
      refresh();
    } catch {
      setFailed(true);
      setMessage("Action failed. Check the selected scope and try again.");
    } finally { setBusy(false); }
  }
  const feedback = <>{confirmation}{message && <Notice tone={failed ? "danger" : "success"}>{t(message)}</Notice>}</>;
  return { busy, run, feedback };
}

type Profile = Awaited<ReturnType<typeof service.list>>[number];
type Suggestion = Awaited<ReturnType<typeof service.suggestions>>[number];

export function IntelligenceProfiles({ tenant }: { tenant: string }) {
  const t = useText();
  const profiles = useResource(useCallback(() => service.list(tenant), [tenant]));
  const suggestions = useResource(useCallback(() => service.suggestions(tenant), [tenant]));
  const actions = useActions();
  const [selected, setSelected] = useState<Profile>();
  const [label, setLabel] = useState("");
  const refresh = () => { profiles.reload(); suggestions.reload(); };
  const columns: Column<Profile>[] = [
    { key: "fingerprint", header: "Fingerprint", render: (row) => <button className="text-accent" onClick={() => setSelected(row)}>{row.fingerprint}</button> },
    { key: "tags", header: "Tags", render: (row) => row.tags?.join(", ") || "—" },
    { key: "confidence", header: "Confidence", render: (row) => Number.isFinite(row.confidence) ? `${(row.confidence * 100).toFixed(1)}%` : "—", sortValue: (row) => row.confidence },
    { key: "next", header: "Predicted next event", render: (row) => row.predicted_next_event || "—" },
  ];
  const reviews: Column<Suggestion>[] = [
    { key: "fingerprint", header: "Fingerprint", render: (row) => row.fingerprint },
    { key: "label", header: "Label", render: (row) => row.label },
    { key: "confidence", header: "Confidence", render: (row) => `${(row.confidence * 100).toFixed(1)}%`, sortValue: (row) => row.confidence },
    { key: "evidence", header: "Evidence", render: (row) => <details><summary className="cursor-pointer text-accent">{t("Evidence")}</summary><JsonView value={JSON.stringify({ reasons: row.reasons, evidence: row.evidence, source: row.model_source }, null, 2)} /></details> },
    { key: "actions", header: "Review", render: (row) => <div className="flex gap-2">
      {(["accepted", "denied"] as const).map((decision) => <Button key={decision} variant="secondary" disabled={actions.busy}
        onClick={() => void actions.run(() => service.reviewSuggestion(tenant, row.fingerprint, row.label, decision), refresh)}>
        {t(decision === "accepted" ? "Accept" : "Deny")}</Button>)}
    </div> },
  ];
  return <div className="space-y-4">
    {actions.feedback}
    <Section title={t("Behavior profiles")} action={<Button variant="secondary" disabled={actions.busy}
      onClick={() => void actions.run(() => service.refresh(tenant), refresh, "Refresh behavior profiles?")}>{t("Refresh profiles")}</Button>}>
      <Resource resource={profiles}>{(rows) => <DataTable columns={columns} rows={rows} rowKey={(row) => row.fingerprint} showActions={false} />}</Resource>
    </Section>
    {selected && <Section title={t("Profile details")} action={<Button variant="ghost" onClick={() => setSelected(undefined)}>{t("Close")}</Button>}>
      <div className="space-y-3 p-4">
        <p className="break-all font-mono text-sm">{selected.fingerprint}</p>
        <JsonView value={JSON.stringify({ scores: selected.scores, features: selected.features }, null, 2)} />
        <form className="flex flex-wrap items-end gap-2" onSubmit={(event) => {
          event.preventDefault();
          if (label.trim()) void actions.run(async () => { await service.label(tenant, selected.fingerprint, label.trim()); setLabel(""); setSelected(undefined); }, refresh);
        }}>
          <label className="space-y-1 text-sm"><span>{t("Label")}</span><ControlInput value={label} maxLength={80} onChange={(event) => setLabel(event.target.value)} required /></label>
          <Button type="submit" disabled={!label.trim() || actions.busy}>{t("Save label")}</Button>
        </form>
      </div>
    </Section>}
    <Section title={t("Label suggestions")}><Resource resource={suggestions}>{(rows) =>
      <DataTable columns={reviews} rows={rows} rowKey={(row) => row.fingerprint + ":" + row.label} showActions={false} />}</Resource></Section>
  </div>;
}

export function IntelligenceTraining({ tenant }: { tenant: string }) {
  const t = useText();
  const actions = useActions();
  const [label, setLabel] = useState("buyer");
  const [applied, setApplied] = useState("buyer");
  const readiness = useResource(useCallback(() => service.readiness(tenant, applied), [tenant, applied]));
  const runs = useResource(useCallback(() => service.trainingRuns(tenant, applied), [tenant, applied]));
  const pipeline = useResource(useCallback(() => service.pipelineRuns(tenant), [tenant]));
  const refresh = () => { readiness.reload(); runs.reload(); pipeline.reload(); };
  useEffect(() => {
    if (!pipeline.data?.some((run) => ["pending", "running", "queued"].includes(run.Status))) return;
    const timer = window.setInterval(pipeline.reload, 5000);
    return () => window.clearInterval(timer);
  }, [pipeline.data, pipeline.reload]);
  type Run = NonNullable<typeof runs.data>[number];
  type Job = NonNullable<typeof pipeline.data>[number];
  const columns: Column<Run>[] = [
    { key: "label", header: "Label", render: (row) => row.label },
    { key: "examples", header: "Examples", render: (row) => row.examples },
    { key: "status", header: "Status", render: (row) => row.status },
    { key: "date", header: "Created", render: (row) => new Date(row.created_at).toLocaleString() },
    { key: "metrics", header: "Metrics", render: (row) => <JsonView value={row.metrics} /> },
  ];
  const jobs: Column<Job>[] = [
    { key: "stage", header: "Stage", render: (row) => row.Stage },
    { key: "status", header: "Status", render: (row) => row.Status },
    { key: "progress", header: "Progress", render: (row) => `${row.Progress}%` },
    { key: "error", header: "Error", render: (row) => row.Error || "—" },
    { key: "retry", header: "Actions", render: (row) => row.Status === "failed" ?
      <Button variant="secondary" disabled={actions.busy} onClick={() => void actions.run(() => service.retryPipeline(tenant, row.ID), refresh, "Retry training pipeline?")}>{t("Retry")}</Button> : null },
  ];
  return <div className="space-y-4">
    {actions.feedback}
    <Section title={t("Training readiness")}>
      <form className="flex flex-wrap items-end gap-2 p-4" onSubmit={(event) => { event.preventDefault(); if (label.trim()) { setApplied(label.trim()); refresh(); } }}>
        <label className="space-y-1 text-sm"><span>{t("Label")}</span><ControlInput value={label} onChange={(e) => setLabel(e.target.value)} required maxLength={80} /></label>
        <Button type="submit" variant="secondary">{t("Apply")}</Button>
        <Button disabled={actions.busy || label.trim() !== applied || applied === "auto"} onClick={() => void actions.run(() => service.train(tenant, applied), refresh, "Train this model?")}>{t("Train model")}</Button>
      </form>
      <Resource resource={readiness}>{(data) => <p className="px-4 pb-4 text-sm">
        {t(data.ready ? "Ready for training" : "Insufficient labels")} · {t("Positive")}: {data.positive} · {t("Negative")}: {data.negative} · {t("Examples")}: {data.examples}
      </p>}</Resource>
    </Section>
    <Section title={t("Training runs")}><Resource resource={runs}>{(rows) => <DataTable columns={columns} rows={rows} rowKey={(row) => row.id} showActions={false} />}</Resource></Section>
    <Section title={t("Training pipeline")} action={<Button disabled={actions.busy} onClick={() => void actions.run(() => service.runPipeline(tenant), refresh, "Run the training pipeline?")}>{t("Run pipeline")}</Button>}>
      <Resource resource={pipeline}>{(rows) => <DataTable columns={jobs} rows={rows} rowKey={(row) => row.ID} showActions={false} />}</Resource>
    </Section>
  </div>;
}

export function IntelligenceModels({ tenant }: { tenant: string }) {
  const t = useText();
  const actions = useActions();
  const [label, setLabel] = useState("behavior");
  const [applied, setApplied] = useState("behavior");
  const models = useResource(useCallback(() => service.models(tenant, applied), [tenant, applied]));
  const layers = useResource(useCallback(() => service.modelLayers(tenant, applied), [tenant, applied]));
  const evaluations = useResource(useCallback(() => service.evaluations(tenant, applied), [tenant, applied]));
  const refresh = () => { models.reload(); layers.reload(); evaluations.reload(); };
  type Model = NonNullable<typeof models.data>[number];
  type Evaluation = NonNullable<typeof evaluations.data>[number];
  const modelColumns: Column<Model>[] = [
    { key: "version", header: "Version", render: (row) => row.Version },
    { key: "algorithm", header: "Algorithm", render: (row) => row.Algorithm },
    { key: "status", header: "Status", render: (row) => row.Status },
    { key: "date", header: "Created", render: (row) => new Date(row.CreatedAt).toLocaleString() },
  ];
  const evaluationColumns: Column<Evaluation>[] = [
    { key: "version", header: "Version", render: (row) => row.ModelVersion },
    { key: "status", header: "Status", render: (row) => row.Status },
    ...(["Accuracy", "Precision", "Recall", "F1", "BrierScore", "CalibrationError", "DriftScore"] as const).map((key) => ({
      key, header: key, render: (row: Evaluation) => Number(row[key]).toFixed(3),
    })),
  ];
  return <div className="space-y-4">
    {actions.feedback}
    <Section title={t("Model controls")}>
      <form className="flex flex-wrap items-end gap-2 p-4" onSubmit={(e) => { e.preventDefault(); if (label.trim()) setApplied(label.trim()); }}>
        <label className="space-y-1 text-sm"><span>{t("Label")}</span><ControlInput value={label} maxLength={80} onChange={(e) => setLabel(e.target.value)} required /></label>
        <Button type="submit" variant="secondary">{t("Apply")}</Button>
        <Button disabled={actions.busy || label.trim() !== applied} onClick={() => void actions.run(() => service.evaluate(tenant, applied), refresh)}>{t("Evaluate")}</Button>
        <Button variant="secondary" disabled={actions.busy || label.trim() !== applied} onClick={() => void actions.run(() => service.promote(tenant, applied), refresh, "Promote the latest model?")}>{t("Promote")}</Button>
        <Button variant="secondary" disabled={actions.busy || label.trim() !== applied} onClick={() => void actions.run(() => service.rollback(tenant, applied), refresh, "Roll back the active model?")}>{t("Rollback")}</Button>
      </form>
    </Section>
    <Section title={t("Model registry")}><Resource resource={models}>{(rows) => <DataTable columns={modelColumns} rows={rows} rowKey={(row) => row.ID} showActions={false} />}</Resource></Section>
    <Section title={t("Model layers")}><Resource resource={layers}>{(rows) => <DataTable columns={modelColumns} rows={rows} rowKey={(row) => row.ID} showActions={false} />}</Resource></Section>
    <Section title={t("Evaluations")}><Resource resource={evaluations}>{(rows) => <DataTable columns={evaluationColumns} rows={rows} rowKey={(row) => row.ID} showActions={false} />}</Resource></Section>
  </div>;
}

export function IntelligenceQuality({ tenant }: { tenant: string }) {
  const t = useText();
  const actions = useActions();
  const quality = useResource(useCallback(() => service.quality(tenant), [tenant]));
  const [status, setStatus] = useState("open");
  const alerts = useResource(useCallback(() => service.alerts(tenant, status === "all" ? "" : status), [tenant, status]));
  const refresh = () => { quality.reload(); alerts.reload(); };
  type Alert = NonNullable<typeof alerts.data>[number];
  const columns: Column<Alert>[] = [
    { key: "kind", header: "Type", render: (row) => row.Kind },
    { key: "severity", header: "Severity", render: (row) => row.Severity },
    { key: "message", header: "Message", render: (row) => row.Message },
    { key: "status", header: "Status", render: (row) => row.Status },
    { key: "resolve", header: "Actions", render: (row) => row.Status === "open" ?
      <Button variant="secondary" disabled={actions.busy} onClick={() => void actions.run(() => service.resolveAlert(tenant, row.ID), refresh, "Resolve this alert?")}>{t("Resolve")}</Button> : null },
  ];
  return <div className="space-y-4">
    {actions.feedback}
    <Section title={t("Data quality")} action={<Button disabled={actions.busy} onClick={() => void actions.run(() => service.assessQuality(tenant), refresh)}>{t("Assess quality")}</Button>}>
      <Resource resource={quality}>{(data) => <dl className="grid gap-3 p-4 sm:grid-cols-3">
        {Object.entries({ Status: data.status, "Coverage score": data.coverage_score, Profiles: data.profiles, Events: data.events,
          Sessions: data.sessions, "Missing identity": data.missing_identity, "Missing features": data.missing_features, "Duplicate users": data.duplicate_users }).map(([key, value]) =>
          <div key={key}><dt className="text-xs text-fg-muted">{t(key)}</dt><dd className="font-medium">{String(value)}</dd></div>)}
      </dl>}</Resource>
    </Section>
    <Section title={t("Intelligence alerts")} action={<ControlSelect aria-label={t("Status")} value={status} onChange={(e) => setStatus(e.target.value)}>
      <option value="open">{t("Open")}</option><option value="resolved">{t("Resolved")}</option><option value="all">{t("All")}</option>
    </ControlSelect>}>
      <Resource resource={alerts}>{(rows) => <DataTable columns={columns} rows={rows} rowKey={(row) => row.ID} showActions={false} />}</Resource>
    </Section>
  </div>;
}
