"use client";

import { useEffect, useState } from "react";
import dynamic from "next/dynamic";
import {
  ControlInput,
  ControlSelect,
  ControlTextarea,
  EmptyState,
  Notice,
} from "./DesignSystem";
import { Button } from "./Button";
import { translate, useLanguage } from "./LanguageContext";
import type { CustomWidgetConfig, WidgetVisualization } from "@/lib/api";

const LineTrend = dynamic(() => import("./Chart").then((m) => m.LineTrend), {
  ssr: false,
});
const BarBreakdown = dynamic(
  () => import("./Chart").then((m) => m.BarBreakdown),
  { ssr: false },
);
const PieBreakdown = dynamic(
  () => import("./Chart").then((m) => m.PieBreakdown),
  { ssr: false },
);

type Result = { columns: string[]; rows: unknown[][]; truncated: boolean };
const visualizations: WidgetVisualization[] = [
  "metric",
  "line",
  "bar",
  "pie",
  "table",
];

async function queryWidget(
  sql: string,
  tenant: string,
  from: number,
  to: number,
  signal?: AbortSignal,
): Promise<Result> {
  const response = await fetch("/api/proxy/query-explorer", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ tenant_id: tenant, sql, from_ts: from, to_ts: to }),
    signal,
  });
  if (!response.ok) throw new Error("Query failed");
  const result = (await response.json()) as Result;
  if (!Array.isArray(result.columns) || !Array.isArray(result.rows))
    throw new Error("Query failed");
  return result;
}

export function CustomDashboardWidget({
  config,
  editing,
  tenant,
  from: dashboardFrom,
  to: dashboardTo,
  refresh,
  onChange,
}: {
  config: CustomWidgetConfig;
  editing: boolean;
  tenant: string;
  from: number;
  to: number;
  refresh: number;
  onChange: (patch: Partial<CustomWidgetConfig>) => void;
}) {
  const from = config.timeRange?.from ?? dashboardFrom;
  const to = config.timeRange?.to ?? dashboardTo;
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [result, setResult] = useState<Result>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [preview, setPreview] = useState<Result>();
  const [previewError, setPreviewError] = useState("");
  const [previewing, setPreviewing] = useState(false);

  useEffect(() => {
    setResult(undefined);
    setError("");
    if (editing || !tenant || !from || !to) {
      setLoading(false);
      return;
    }
    const controller = new AbortController();
    setLoading(true);
    queryWidget(config.sql, tenant, from, to, controller.signal)
      .then((value) => {
        if (!controller.signal.aborted) setResult(value);
      })
      .catch(() => {
        if (!controller.signal.aborted) setError("Query failed");
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [config.sql, editing, tenant, from, to, refresh]);

  async function runPreview() {
    if (!tenant || !config.sql.trim()) return;
    setPreviewing(true);
    setPreviewError("");
    try {
      setPreview(await queryWidget(config.sql, tenant, from, to));
    } catch {
      setPreview(undefined);
      setPreviewError("Query failed");
    } finally {
      setPreviewing(false);
    }
  }

  if (editing)
    return (
      <div className="space-y-3 border-t border-border p-4">
        <label className="eye-field">
          {t("Visualization")}
          <ControlSelect
            value={config.visualization}
            onChange={(e) =>
              onChange({ visualization: e.target.value as WidgetVisualization })
            }
          >
            {visualizations.map((v) => (
              <option key={v} value={v}>
                {t(v[0].toUpperCase() + v.slice(1))}
              </option>
            ))}
          </ControlSelect>
        </label>
        <label className="eye-field">
          {t("Read-only SQL")}
          <ControlTextarea
            dir="ltr"
            rows={5}
            maxLength={16000}
            className="font-mono"
            value={config.sql}
            onChange={(e) => {
              onChange({ sql: e.target.value });
              setPreview(undefined);
            }}
          />
        </label>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            disabled={!tenant || !config.sql.trim()}
            loading={previewing}
            onClick={() => void runPreview()}
          >
            {t("Preview query")}
          </Button>
          {!tenant && (
            <span className="text-xs text-fg-muted">
              {t("Select a tenant")}
            </span>
          )}
        </div>
        {previewError && <Notice tone="danger">{t(previewError)}</Notice>}
        {config.visualization !== "table" && (
          <label className="eye-field">
            {t("Color")}
            <ControlInput
              type="color"
              value={config.color ?? "#4945c7"}
              onChange={(e) => onChange({ color: e.target.value })}
            />
          </label>
        )}
        {config.visualization !== "table" && (
          <>
            {(["x", "y"] as const)
              .filter(
                (axis) => axis === "y" || config.visualization !== "metric",
              )
              .map((axis) => (
                <label key={axis} className="eye-field">
                  {t(axis === "x" ? "Label column" : "Value column")}
                  {preview ? (
                    <ControlSelect
                      value={config[axis]}
                      onChange={(e) =>
                        onChange({ [axis]: Number(e.target.value) })
                      }
                    >
                      {preview.columns.map((name, i) => (
                        <option key={i} value={i}>
                          {name}
                        </option>
                      ))}
                    </ControlSelect>
                  ) : (
                    <ControlInput
                      type="number"
                      min={0}
                      max={99}
                      value={config[axis]}
                      onChange={(e) =>
                        onChange({
                          [axis]: Math.max(
                            0,
                            Math.min(99, Number(e.target.value) || 0),
                          ),
                        })
                      }
                    />
                  )}
                </label>
              ))}
            {config.visualization !== "metric" && (
              <label className="eye-field">
                {t("Chart height")}
                <ControlInput
                  type="number"
                  min={160}
                  max={640}
                  value={config.height ?? 240}
                  onChange={(e) =>
                    onChange({
                      height: Math.max(
                        160,
                        Math.min(640, Number(e.target.value) || 160),
                      ),
                    })
                  }
                />
              </label>
            )}
          </>
        )}
        {preview && preview.rows.length > 0 && (
          <div className="max-h-48 overflow-auto rounded border border-border">
            <table className="w-full text-start text-xs"><thead><tr>{preview.columns.map((column, i) =>
              <th key={i} className="px-2 py-1 text-start">{column}</th>)}</tr></thead>
              <tbody>{preview.rows.slice(0, 10).map((row, i) => <tr key={i} className="border-t border-border">
                {row.map((cell, j) => <td key={j} className="px-2 py-1"><bdi>{String(cell ?? "—")}</bdi></td>)}
              </tr>)}</tbody></table>
          </div>
        )}
        {preview && (
          <p className="text-xs text-fg-muted">
            {preview.rows.length.toLocaleString(language)} {t("Rows")} ·{" "}
            {preview.columns.join(", ")}
          </p>
        )}
      </div>
    );

  if (!tenant) return <EmptyState title={t("Select a tenant")} />;
  if (loading)
    return (
      <p role="status" className="p-4 text-sm text-fg-muted">
        {t("Loading…")}
      </p>
    );
  if (error)
    return (
      <div className="p-4">
        <Notice tone="danger">{t(error)}</Notice>
      </div>
    );
  if (!result?.rows.length) return <EmptyState title={t("No data yet.")} />;
  if (config.visualization === "table")
    return (
      <div className="max-h-96 overflow-auto">
        <table className="eye-data-table w-full text-sm">
          <thead>
            <tr>
              {result.columns.map((col, i) => (
                <th className="px-3 py-2 text-start" key={i}>
                  {col}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {result.rows.map((row, i) => (
              <tr key={i} className="border-t border-border">
                {row.map((cell, j) => (
                  <td key={j} className="px-3 py-2">
                    <bdi>{String(cell ?? "—")}</bdi>
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  if (config.visualization === "metric")
    return (
      <p className="eye-metric-value px-4 pb-4">
        {String(result.rows[0][config.y] ?? "—")}
      </p>
    );
  const points = result.rows.flatMap((row) => {
    const value = Number(row[config.y]);
    return row[config.y] != null && Number.isFinite(value)
      ? [{ label: String(row[config.x] ?? "—"), value }]
      : [];
  });
  if (!points.length) return <EmptyState title={t("No data yet.")} />;
  const props = {
    data: points,
    height: config.height ?? 240,
    color: config.color,
    legend: result.columns[config.y] ?? t("Value"),
  };
  return (
    <div className="min-w-0 p-3" dir="ltr">
      {config.visualization === "line" ? (
        <LineTrend {...props} />
      ) : config.visualization === "pie" ? (
        <PieBreakdown {...props} />
      ) : (
        <BarBreakdown {...props} />
      )}
      {result.truncated && (
        <p className="text-xs text-fg-muted">
          {t("Results limited to 1000 rows.")}
        </p>
      )}
    </div>
  );
}
