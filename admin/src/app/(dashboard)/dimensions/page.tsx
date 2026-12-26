"use client";
import { ControlInput, Notice, PageTitle } from "@/components/DesignSystem";
import { SmartSelect as ControlSelect } from "@/components/SmartSelect";
import { useState, useEffect, useRef } from "react";
import {
  BarChart,
  Bar,
  XAxis,
  YAxis,
  Tooltip,
  ResponsiveContainer,
  PieChart,
  Pie,
  LineChart,
  Line,
  Legend,
  Cell,
} from "recharts";
import { useTenant } from "@/components/TenantContext";
import { useTimeRange } from "@/components/TimeRangeContext";
import { translate, useLanguage } from "@/components/LanguageContext";
type Filter = { key: string; mode: string; value: string };
type Profile = { key: string; present: number; numeric: number; arrays: number; examples: string[] };
type Result = {
  associations?: { x: string; y: string; r: number; n: number }[];
  association_scanned?: number;
  profiles?: Profile[];
  execution?: string;
  matched: number;
  correlation?: number;
  correlation_n: number;
  events?: { type: string; timestamp: number; dims: Record<string, unknown> }[];
  types: string[];
  keys: string[];
  rows: { group: string; split: string; value: number; count: number; valid: number }[];
  scanned: number;
  truncated: boolean;
};
const control =
  "max-w-full rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs text-fg focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent disabled:opacity-40";
const tooltipStyle = {
  backgroundColor: "#111827",
  color: "#f9fafb",
  border: "1px solid #64748b",
  borderRadius: 8,
  padding: "10px 12px",
  fontSize: 12,
  maxWidth: 300,
  whiteSpace: "normal" as const,
  overflowWrap: "anywhere" as const,
  boxShadow: "0 4px 16px #0004",
};
const tooltipProps = {
  contentStyle: tooltipStyle,
  labelStyle: { color: "#f9fafb", fontWeight: 600, marginBottom: 6 },
  itemStyle: { color: "#f9fafb" },
  wrapperStyle: { zIndex: 50 },
  cursor: { fill: "rgba(100,116,139,.12)" },
};
const shortLabel = (s: unknown) => (String(s).length > 22 ? String(s).slice(0, 21) + "…" : String(s));
export default function DimensionsPage() {
  const { tenantId, tenants } = useTenant();
  const schemaScope = useRef("");
  const { from, to } = useTimeRange();
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [overview, setOverview] = useState(false);
  const [discover, setDiscover] = useState(false);
  const [question, setQuestion] = useState("");
  const [questionError, setQuestionError] = useState(false);
  const [autoChart, setAutoChart] = useState(true);
  const [dimensionSearch, setDimensionSearch] = useState("");
  const [comparisonError, setComparisonError] = useState(false);
  const [comparisonTenant, setComparisonTenant] = useState("");
  const [tenantResult, setTenantResult] = useState<Result | null>(null);
  const [showTable, setShowTable] = useState(false);
  const [fullRange, setFullRange] = useState(false);
  const [anomalies, setAnomalies] = useState(false);
  const [filters, setFilters] = useState<Filter[]>([]);
  const [logic, setLogic] = useState("and");
  const [correlate, setCorrelate] = useState("");
  const [compare, setCompare] = useState(false);
  const [previous, setPrevious] = useState<Result | null>(null);
  const [drill, setDrill] = useState<{ group: string; split: string } | null>(null);
  const [drillData, setDrillData] = useState<Result | null>(null);
  const [presetName, setPresetName] = useState("");
  const [filterKey, setFilterKey] = useState("");
  const [filterValue, setFilterValue] = useState("");
  const [filterMode, setFilterMode] = useState("equal");
  const [timeBucket, setTimeBucket] = useState("");
  const [top, setTop] = useState(25);
  const [percent, setPercent] = useState(false);
  const [sortBy, setSortBy] = useState("value");
  const [ascending, setAscending] = useState(false);
  const [page, setPage] = useState(0);
  const [types, setTypes] = useState<string[]>([]);
  const [group, setGroup] = useState("@event");
  const [split, setSplit] = useState("");
  const [metric, setMetric] = useState("");
  const [operation, setOperation] = useState("count");
  const [explode, setExplode] = useState(false);
  const [view, setView] = useState("Bar chart");
  const [data, setData] = useState<Result | null>(null);
  const [schema, setSchema] = useState<{ keys: string[]; types: string[]; profiles: Profile[] }>({
    keys: [],
    types: [],
    profiles: [],
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [search, setSearch] = useState("");
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    const scope = JSON.stringify([tenantId, from, to, types]);
    if (schemaScope.current !== scope) {
      schemaScope.current = scope;
      setSchema({ keys: [], types: [], profiles: [] });
    }
    if (!tenantId || !to) {
      setData(null);
      setBusy(false);
      return;
    }
    const controller = new AbortController();
    setBusy(true);
    setError("");
    setData(null);
    const payload = {
      tenant_id: tenantId,
      from_ts: from,
      to_ts: to,
      types,
      group,
      split,
      metric,
      operation,
      explode,
      filter_key: filterKey,
      filter_value: filterValue,
      filter_mode: filterMode,
      time_bucket: timeBucket,
      filters,
      filter_logic: logic,
      correlate,
      full_range: fullRange,
      discover_correlations: discover,
    };
    setPrevious(null);
    setDrillData(null);
    setTenantResult(null);
    setComparisonError(false);
    const request = (body: object) =>
      fetch("/api/proxy/query-explorer?mode=dimensions", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        signal: controller.signal,
        body: JSON.stringify(body),
      }).then(async (r) => {
        if (!r.ok) throw Error("Dimension analysis failed");
        return (await r.json()) as Result;
      });
    const timer = setTimeout(() => {
      request(payload)
        .then((r) => {
          if (!controller.signal.aborted) {
            setData(r);
            setSchema((old) => ({
              keys: r.keys.length ? r.keys : old.keys,
              types: r.types,
              profiles: r.profiles || old.profiles,
            }));
          }
        })
        .catch(() => {
          if (!controller.signal.aborted) setError("Dimension analysis failed");
        })
        .finally(() => {
          if (!controller.signal.aborted) setBusy(false);
        });
      if (compare && from > 0)
        request({ ...payload, from_ts: Math.max(0, from - (to - from) - 1), to_ts: from - 1 })
          .then((r) => {
            if (!controller.signal.aborted) setPrevious(r);
          })
          .catch(() => {
            if (!controller.signal.aborted) setComparisonError(true);
          });
      if (comparisonTenant && comparisonTenant !== tenantId)
        request({ ...payload, tenant_id: comparisonTenant })
          .then((r) => {
            if (!controller.signal.aborted) setTenantResult(r);
          })
          .catch(() => {
            if (!controller.signal.aborted) setComparisonError(true);
          });
      if (drill)
        request({ ...payload, drill_group: drill.group, drill_split: drill.split })
          .then((r) => {
            if (!controller.signal.aborted) setDrillData(r);
          })
          .catch(() => {
            if (!controller.signal.aborted) setComparisonError(true);
          });
    }, 250);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [
    tenantId,
    from,
    to,
    types,
    group,
    split,
    metric,
    operation,
    explode,
    filterKey,
    filterValue,
    filterMode,
    timeBucket,
    refresh,
    filters,
    logic,
    correlate,
    compare,
    drill,
    fullRange,
    comparisonTenant,
    discover,
  ]);
  const tenantLookup = new Map(
    (tenantResult?.rows || []).map((r) => [JSON.stringify([r.group, r.split]), r.value]),
  );
  const previousLookup = new Map(
    (previous?.rows || []).map((r) => [JSON.stringify([r.group, r.split]), r.value]),
  );
  const rows = (data?.rows || []).filter((r) =>
    (r.group + " " + r.split).toLowerCase().includes(search.toLowerCase()),
  );
  const total = rows.reduce((n, r) => n + r.value, 0);
  const additive =
    (operation === "count" || operation === "sum" || operation === "missing") &&
    rows.every((r) => r.value >= 0);
  const ordered = [...rows].sort((a, b) => {
    const cmp = timeBucket
      ? a.group.localeCompare(b.group)
      : sortBy === "group"
        ? a.group.localeCompare(b.group)
        : sortBy === "count"
          ? a.count - b.count
          : a.value - b.value;
    return timeBucket || ascending ? cmp : -cmp;
  });
  const formatNumber = (n: number) => new Intl.NumberFormat(language, { maximumFractionDigits: 3 }).format(n);
  const formatAxis = (n: number) =>
    new Intl.NumberFormat(language, { notation: "compact", maximumFractionDigits: 1 }).format(n);
  const isValid = (r: Result["rows"][number]) =>
    ["count", "distinct", "missing"].includes(operation) || r.valid > 0;
  const chart = (
    timeBucket ? ordered.filter(isValid).slice(-top) : ordered.filter(isValid).slice(0, top)
  ).map((r) => ({
    ...r,
    value: percent && additive && total !== 0 ? (r.value / total) * 100 : r.value,
    label: r.split ? r.group + " / " + r.split : r.group,
  }));
  const series = [...new Set(ordered.map((r) => r.split))].slice(0, 12);
  const allPivotGroups = [...new Set(ordered.map((r) => r.group))];
  const pivotGroups = timeBucket ? allPivotGroups.slice(-top) : allPivotGroups.slice(0, top);
  const lookup = new Map(ordered.map((r) => [JSON.stringify([r.group, r.split]), r]));
  const colors = ["#6366f1", "#14b8a6", "#f59e0b", "#ec4899", "#64748b", "#0ea5e9"];
  const pivot = pivotGroups.map((g) => ({
    label: g,
    ...Object.fromEntries(
      series.map((s, i) => [
        "s" + i,
        (() => {
          const r = lookup.get(JSON.stringify([g, s]));
          return r && isValid(r) ? (percent && additive && total ? (r.value / total) * 100 : r.value) : null;
        })(),
      ]),
    ),
  }));
  const maxAbs = Math.max(1, ...ordered.map((r) => Math.abs(r.value)));
  const outliers = new Set<string>();
  if (anomalies && timeBucket && !data?.truncated) {
    for (const s of series) {
      const values = ordered.filter((r) => r.split === s && isValid(r));
      if (values.length < 5) continue;
      const mean = values.reduce((n, r) => n + r.value, 0) / values.length;
      const sd = Math.sqrt(values.reduce((n, r) => n + (r.value - mean) ** 2, 0) / values.length);
      if (sd > 0)
        for (const r of values)
          if (Math.abs(r.value - mean) / sd >= 3) outliers.add(JSON.stringify([r.group, r.split]));
    }
  }
  const currentPage = Math.min(page, Math.max(0, Math.ceil(rows.length / 25) - 1));
  const keys = [
    ...new Set(
      [...schema.keys, group, split, metric, ...filters.map((f) => f.key), filterKey, correlate].filter(
        (k) => k && k !== "@event",
      ),
    ),
  ];
  const recommendedView = timeBucket
    ? "Line chart"
    : split && new Set(rows.map((r) => r.split)).size <= 12
      ? "Stacked bar"
      : rows.length > 40
        ? "Table"
        : "Bar chart";
  useEffect(() => {
    if (data && (autoChart || (view === "Pie chart" && !additive))) setView(recommendedView);
  }, [autoChart, data, recommendedView, view, additive]);
  const recommendations = schema.profiles.filter((p) => p.present > 0).slice(0, 8);
  const numericRecommendations = schema.profiles
    .filter((p) => p.numeric > 0 && p.numeric / p.present >= 0.8)
    .slice(0, 3);
  const leading =
    additive && total > 0 && !data?.truncated ? [...rows].sort((a, b) => b.value - a.value)[0] : undefined;
  const validRows = rows.filter(isValid).length;
  const overviewRows = [...rows]
    .filter(isValid)
    .sort((a, b) => b.value - a.value)
    .slice(0, 8)
    .map((r) => ({ ...r, label: r.split ? r.group + " / " + r.split : r.group }));
  const coverageRows = (data?.profiles || [])
    .slice(0, 6)
    .map((p) => ({ label: p.key, value: p.present, numeric: p.numeric }));
  const concentration =
    additive && total > 0 && !data?.truncated
      ? (overviewRows.slice(0, 3).reduce((n, r) => n + r.value, 0) / total) * 100
      : null;
  function focusRow(r: Result["rows"][number]) {
    if (timeBucket) {
      setDrill({ group: r.group, split: r.split });
      return;
    }
    if (group === "@event") {
      setTypes([r.group]);
      return;
    }
    if (group) {
      if (logic === "or" && filters.length > 0) {
        setDrill({ group: r.group, split: r.split });
        return;
      }
      setLogic("and");
      setFilters((old) => [
        ...old.filter((f) => f.key !== group).slice(0, 19),
        { key: group, mode: r.group === "(missing)" ? "missing" : "equal", value: r.group },
      ]);
    }
  }
  function interpretQuestion() {
    const q = question.trim().toLowerCase();
    const match = q.match(/^(count|average|avg|sum|min|max|median|p95|distinct)\s+(?:(.*?)\s+)?by\s+(.+)$/);
    if (!match) {
      setQuestionError(true);
      return;
    }
    const op = match[1] === "average" ? "avg" : match[1];
    const field = keys.find((k) => k.toLowerCase() === match[3].trim());
    const m = keys.find((k) => k.toLowerCase() === (match[2] || "").trim());
    if (!field || (op !== "count" && !m)) {
      setQuestionError(true);
      return;
    }
    setQuestionError(false);
    setGroup(field);
    setMetric(m || "");
    setOperation(op);
    setTimeBucket("");
    setSplit("");
    setAutoChart(true);
  }
  const comparable = !!(compare && !timeBucket && previous && data && !previous.truncated && !data.truncated);
  const canDecompose = comparable && !explode && !split && ["count", "sum", "missing"].includes(operation);
  const currentMap = new Map((data?.rows || []).map((r) => [JSON.stringify([r.group, r.split]), r]));
  const priorMap = new Map((previous?.rows || []).map((r) => [JSON.stringify([r.group, r.split]), r]));
  const changes = comparable
    ? [...new Set([...currentMap.keys(), ...priorMap.keys()])]
        .flatMap((k) => {
          const now = currentMap.get(k),
            old = priorMap.get(k);
          if ((now && !isValid(now)) || (old && !isValid(old)) || (!canDecompose && (!now || !old)))
            return [];
          const row = now || old!;
          const before = old?.value ?? 0,
            after = now?.value ?? 0;
          return [
            {
              row,
              delta: after - before,
              relative: before === 0 ? null : ((after - before) / Math.abs(before)) * 100,
              before,
              after,
              status: !old ? "New group" : !now ? "Disappeared group" : "",
            },
          ];
        })
        .filter((c) => c.delta !== 0)
        .sort((a, b) => Math.abs(b.delta) - Math.abs(a.delta))
    : [];
  const netChange = canDecompose ? changes.reduce((n, c) => n + c.delta, 0) : null;
  const grossChange = changes.reduce((n, c) => n + Math.abs(c.delta), 0);

  function savePreset() {
    if (!presetName.trim()) return;
    localStorage.setItem(
      "eye.dimensions." + presetName.trim(),
      JSON.stringify({
        types,
        group,
        split,
        metric,
        operation,
        explode,
        filters,
        logic,
        correlate,
        timeBucket,
        filterKey,
        filterValue,
        filterMode,
        view,
      }),
    );
  }
  function loadPreset() {
    try {
      const p = JSON.parse(localStorage.getItem("eye.dimensions." + presetName.trim()) || "null");
      if (!p) return;
      setTypes(p.types);
      setGroup(p.group);
      setSplit(p.split);
      setMetric(p.metric);
      setOperation(p.operation);
      setExplode(p.explode);
      setFilters(p.filters);
      setLogic(p.logic);
      setCorrelate(p.correlate);
      setTimeBucket(p.timeBucket);
      setFilterKey(p.filterKey);
      setFilterValue(p.filterValue);
      setFilterMode(p.filterMode);
      setView(p.view);
    } catch {
      setError("Dimension analysis failed");
    }
  }
  function exportCSV() {
    const quote = (v: unknown) => {
      const s = String(v ?? "");
      return (
        '"' + (/^[\s]*[=+@-]/.test(s) && typeof v === "string" ? "\'" + s : s).replaceAll('"', '""') + '"'
      );
    };
    const body = [
      ["group", "split", "value", "count", "valid"],
      ...ordered.map((r) => [r.group, r.split, r.value, r.count, r.valid]),
    ]
      .map((r) => r.map(quote).join(","))
      .join("\r\n");
    const url = URL.createObjectURL(new Blob([body], { type: "text/csv" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "dimensions.csv";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  function exportJSON() {
    const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: "application/json" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "dimensions.json";
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <main className="space-y-3 p-4">
      <header>
        <div className="flex items-center justify-between">
          <PageTitle>{t("Dimensions Explorer")}</PageTitle>
          <button className={control} disabled={busy} onClick={() => setRefresh((v) => v + 1)}>
            {t("Refresh")}
          </button>
        </div>
        <p className="text-xs text-fg-muted">
          {t("Analyze event dimensions using the global tenant and time range")}
        </p>
      </header>
      {!tenantId ? (
        <p>{t("Select a tenant before running a query.")}</p>
      ) : (
        <>
          <section className="space-y-3 rounded-lg border border-border bg-surface p-3">
            <form
              className="flex flex-wrap items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault();
                interpretQuestion();
              }}
            >
              <ControlInput
                className={control + " flex-1 min-w-40"}
                aria-label={t("Describe an analysis")}
                placeholder={t("Example: average duration by country")}
                value={question}
                onChange={(e) => {
                  setQuestion(e.target.value);
                  setQuestionError(false);
                }}
              />
              <button className={control} disabled={!question.trim()}>
                {t("Apply analysis")}
              </button>
            </form>
            {questionError && (
              <Notice tone="danger">
                {t("Use count by dimension or average metric by dimension with discovered names")}
              </Notice>
            )}
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-xs font-medium">{t("Event types")}</span>
              <ControlSelect searchable
                className={control}
                aria-label={t("Add event type")}
                value=""
                onChange={(e) => {
                  if (e.target.value) setTypes((v) => [...v, e.target.value]);
                }}
              >
                <option value="">{t("Add event type")}</option>
                {schema.types
                  .filter((x) => !types.includes(x))
                  .map((x) => (
                    <option key={x}>{x}</option>
                  ))}
              </ControlSelect>
              {types.map((x) => (
                <button
                  className={control}
                  key={x}
                  title={t("Remove event type")}
                  onClick={() => setTypes((v) => v.filter((y) => y !== x))}
                >
                  {x} ×
                </button>
              ))}
              <button className={control} onClick={() => setTypes([])}>
                {t("All event types")}
              </button>
            </div>
            <div className="flex flex-wrap gap-3">
              <label className="text-xs">
                {t("Group by")}{" "}
                <ControlSelect searchable className={control} value={group} onChange={(e) => setGroup(e.target.value)}>
                  <option value="">{t("Select dimension")}</option>
                  <option value="@event">{t("Event types")}</option>
                  {keys
                    .filter((k) => k !== "@event")
                    .map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                </ControlSelect>
              </label>
              <label className="text-xs">
                {t("Split by")}{" "}
                <ControlSelect searchable className={control} value={split} onChange={(e) => setSplit(e.target.value)}>
                  <option value="">{t("None")}</option>
                  <option value="@event">{t("Event types")}</option>
                  {keys.map((k) => (
                    <option key={k}>{k}</option>
                  ))}
                </ControlSelect>
              </label>
              <label className="text-xs">
                {t("Aggregation")}{" "}
                <ControlSelect
                  className={control}
                  value={operation}
                  onChange={(e) => setOperation(e.target.value)}
                >
                  {[
                    "count",
                    "distinct",
                    "sum",
                    "avg",
                    "min",
                    "max",
                    "missing",
                    "median",
                    "p90",
                    "p95",
                    "p99",
                    "stddev",
                  ].map((k) => (
                    <option key={k} value={k}>
                      {t(k)}
                    </option>
                  ))}
                </ControlSelect>
              </label>
              {operation !== "count" && (
                <label className="text-xs">
                  {t("Metric dimension")}{" "}
                  <ControlSelect searchable
                    className={control}
                    value={metric}
                    onChange={(e) => setMetric(e.target.value)}
                  >
                    <option value="">{t("Select dimension")}</option>
                    {keys.map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                  </ControlSelect>
                </label>
              )}
              <label className="text-xs" title={t("Count each unique array item separately")}>
                <ControlInput
                  type="checkbox"
                  checked={explode}
                  onChange={(e) => setExplode(e.target.checked)}
                />{" "}
                {t("Explode arrays")}
              </label>
            </div>
            <details className="border-t border-border pt-2">
              <summary className="cursor-pointer text-xs font-medium">{t("Advanced analysis")}</summary>
              <div className="mt-2 flex flex-wrap items-center gap-2">
                <label className="text-xs">
                  {t("Time bucket")}{" "}
                  <ControlSelect
                    className={control}
                    value={timeBucket}
                    onChange={(e) => setTimeBucket(e.target.value)}
                  >
                    {["", "hour", "day", "month"].map((k) => (
                      <option key={k} value={k}>
                        {t(k || "None")}
                      </option>
                    ))}
                  </ControlSelect>
                </label>
                <label className="text-xs">
                  {t("Filter dimension")}{" "}
                  <ControlSelect
                    className={control}
                    value={filterKey}
                    onChange={(e) => setFilterKey(e.target.value)}
                  >
                    <option value="">{t("None")}</option>
                    {keys.map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                  </ControlSelect>
                </label>
                {filterKey && (
                  <>
                    <ControlSelect
                      aria-label={t("Filter operator")}
                      className={control}
                      value={filterMode}
                      onChange={(e) => setFilterMode(e.target.value)}
                    >
                      {["equal", "not_equal", "exists", "missing"].map((k) => (
                        <option key={k} value={k}>
                          {t(k)}
                        </option>
                      ))}
                    </ControlSelect>
                    {["equal", "not_equal"].includes(filterMode) && (
                      <ControlInput
                        aria-label={t("Filter value")}
                        className={control}
                        value={filterValue}
                        onChange={(e) => setFilterValue(e.target.value)}
                      />
                    )}
                  </>
                )}
                <button
                  className={control}
                  onClick={() => {
                    setFilters([]);
                    setLogic("and");
                    setCorrelate("");
                    setCompare(false);
                    setComparisonTenant("");
                    setDrill(null);
                    setFullRange(false);
                    setDiscover(false);
                    setAnomalies(false);
                    setFilterKey("");
                    setFilterValue("");
                    setTimeBucket("");
                    setSplit("");
                    setExplode(false);
                    setOperation("count");
                    setMetric("");
                  }}
                >
                  {t("Reset analysis")}
                </button>
              </div>
              <div className="mt-2 flex flex-wrap gap-2">
                <ControlSelect
                  className={control}
                  aria-label={t("Filter logic")}
                  value={logic}
                  onChange={(e) => setLogic(e.target.value)}
                >
                  <option value="and">AND</option>
                  <option value="or">OR</option>
                </ControlSelect>
                <button
                  className={control}
                  disabled={filters.length >= 20 || !keys.length}
                  onClick={() => setFilters((v) => [...v, { key: keys[0] || "", mode: "equal", value: "" }])}
                >
                  {t("Add filter")}
                </button>
                {filters.map((f, i) => (
                  <div key={i} className="flex gap-1">
                    <ControlSelect searchable
                      className={control}
                      aria-label={t("Filter dimension")}
                      value={f.key}
                      onChange={(e) =>
                        setFilters((v) => v.map((x, j) => (j === i ? { ...x, key: e.target.value } : x)))
                      }
                    >
                      {keys.map((k) => (
                        <option key={k}>{k}</option>
                      ))}
                    </ControlSelect>
                    <ControlSelect
                      className={control}
                      aria-label={t("Filter operator")}
                      value={f.mode}
                      onChange={(e) =>
                        setFilters((v) => v.map((x, j) => (j === i ? { ...x, mode: e.target.value } : x)))
                      }
                    >
                      {["equal", "not_equal", "contains", "exists", "missing"].map((k) => (
                        <option key={k} value={k}>
                          {t(k)}
                        </option>
                      ))}
                    </ControlSelect>
                    <ControlInput
                      className={control}
                      aria-label={t("Filter value")}
                      value={f.value}
                      onChange={(e) =>
                        setFilters((v) => v.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))
                      }
                    />
                    <button
                      className={control}
                      aria-label={t("Remove filter")}
                      onClick={() => setFilters((v) => v.filter((_, j) => j !== i))}
                    >
                      ×
                    </button>
                  </div>
                ))}
              </div>
              <div className="mt-2 flex flex-wrap gap-2">
                <label className="text-xs">
                  <ControlInput
                    type="checkbox"
                    checked={compare}
                    onChange={(e) => setCompare(e.target.checked)}
                  />{" "}
                  {t("Compare previous period")}
                </label>
                <label className="text-xs">
                  {t("Compare tenant")}{" "}
                  <ControlSelect searchable
                    className={control}
                    value={comparisonTenant}
                    onChange={(e) => setComparisonTenant(e.target.value)}
                  >
                    <option value="">{t("None")}</option>
                    {tenants
                      .filter((x) => x.ID !== tenantId)
                      .map((x) => (
                        <option key={x.ID} value={x.ID}>
                          {x.Name}
                        </option>
                      ))}
                  </ControlSelect>
                </label>
                <label className="text-xs">
                  <ControlInput
                    type="checkbox"
                    checked={fullRange}
                    onChange={(e) => setFullRange(e.target.checked)}
                  />{" "}
                  {t("Exact scalar counts")}
                </label>
                <label className="text-xs">
                  <ControlInput
                    type="checkbox"
                    checked={anomalies}
                    onChange={(e) => setAnomalies(e.target.checked)}
                  />{" "}
                  {t("Highlight outliers")}
                </label>
                <label className="text-xs">
                  {t("Correlate with")}{" "}
                  <ControlSelect
                    className={control}
                    value={correlate}
                    onChange={(e) => setCorrelate(e.target.value)}
                  >
                    <option value="">{t("None")}</option>
                    {keys.map((k) => (
                      <option key={k}>{k}</option>
                    ))}
                  </ControlSelect>
                </label>
                <ControlInput
                  className={control}
                  aria-label={t("Analysis name")}
                  value={presetName}
                  onChange={(e) => setPresetName(e.target.value)}
                />
                <button className={control} onClick={savePreset}>
                  {t("Save analysis")}
                </button>
                <button className={control} onClick={loadPreset}>
                  {t("Load analysis")}
                </button>
                <button
                  className={control}
                  onClick={() => localStorage.removeItem("eye.dimensions." + presetName.trim())}
                >
                  {t("Delete analysis")}
                </button>
              </div>
            </details>
            <div className="flex flex-wrap items-center gap-1">
              <span className="text-xs text-fg-muted">{t("Quick analysis")}</span>
              <button
                className={control}
                onClick={() => {
                  setGroup("@event");
                  setTimeBucket("");
                  setSplit("");
                  setOperation("count");
                  setView("Bar chart");
                }}
              >
                {t("Event breakdown")}
              </button>
              <button
                className={control}
                onClick={() => {
                  setTimeBucket(
                    to - from > 86400000 * 90 ? "month" : to - from > 86400000 * 3 ? "day" : "hour",
                  );
                  setSplit("@event");
                  setOperation("count");
                  setView("Line chart");
                }}
              >
                {t("Event trend")}
              </button>
              {keys.slice(0, 10).map((k) => (
                <button key={k} className={control} title={t("Group by")} onClick={() => setGroup(k)}>
                  {k}
                </button>
              ))}
            </div>
            <details className="border-t border-border pt-2">
              <summary className="cursor-pointer text-xs font-medium">{t("Smart recommendations")}</summary>
              <label className="text-xs">
                <ControlInput
                  type="checkbox"
                  checked={discover}
                  onChange={(e) => setDiscover(e.target.checked)}
                />{" "}
                {t("Discover correlations")}
              </label>
              <div className="mt-2 flex flex-wrap gap-1">
                {numericRecommendations.map((p) => (
                  <button
                    key={p.key}
                    className={control}
                    title={p.examples.join(" · ")}
                    onClick={() => {
                      setMetric(p.key);
                      setOperation("avg");
                      setGroup("@event");
                      setTimeBucket("");
                      setView("Bar chart");
                    }}
                  >
                    {t("Average")} · {p.key}
                  </button>
                ))}
                {recommendations
                  .filter((p) => p.arrays > 0)
                  .map((p) => (
                    <button
                      key={p.key}
                      className={control}
                      onClick={() => {
                        setGroup(p.key);
                        setExplode(true);
                        setOperation("count");
                        setTimeBucket("");
                        setView("Bar chart");
                      }}
                    >
                      {t("Explode arrays")} · {p.key}
                    </button>
                  ))}
              </div>
              <ControlInput
                className={control + " mt-2"}
                placeholder={t("Find dimension")}
                value={dimensionSearch}
                onChange={(e) => setDimensionSearch(e.target.value)}
              />
              <div className="mt-1 max-h-44 overflow-auto">
                {schema.profiles
                  .filter((p) => p.key.toLowerCase().includes(dimensionSearch.toLowerCase()))
                  .slice(0, 30)
                  .map((p) => (
                    <div
                      key={p.key}
                      className="flex flex-wrap items-center gap-2 border-b border-border py-1 text-xs"
                    >
                      <button
                        className="font-medium text-accent"
                        onClick={() => {
                          setGroup(p.key);
                          setTimeBucket("");
                          setOperation("count");
                        }}
                      >
                        {p.key}
                      </button>
                      <span className="text-fg-muted">
                        {p.numeric > 0 ? t("Numeric") : p.arrays > 0 ? t("Array") : t("Categorical")} ·{" "}
                        {formatNumber(p.present)}
                      </span>
                      <span className="max-w-64 truncate text-fg-muted" title={p.examples.join(" · ")}>
                        {p.examples.join(" · ")}
                      </span>
                    </div>
                  ))}
              </div>
            </details>
          </section>
          {busy && (
            <p role="status" className="text-xs">
              {t("Loading…")}
            </p>
          )}
          {error && <p role="alert">{t(error)}</p>}
          {data && (
            <section className="space-y-2 rounded-lg border border-border bg-surface p-3">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <span>
                  {t("Events scanned")}: {data.scanned}
                </span>
                <span>
                  {t("Rows")}: {rows.length}
                </span>
                <ControlInput
                  className={control}
                  placeholder={t("Search")}
                  aria-label={t("Search")}
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value);
                    setPage(0);
                  }}
                />
                <ControlSelect
                  className={control}
                  aria-label={t("View")}
                  value={view}
                  onChange={(e) => {
                    setAutoChart(false);
                    setView(e.target.value);
                  }}
                >
                  {["Table", "Bar chart", "Line chart", "Pie chart", "Pivot", "Heatmap", "Stacked bar"].map(
                    (k) => (
                      <option key={k} value={k} disabled={k === "Pie chart" && !additive}>
                        {t(k)}
                      </option>
                    ),
                  )}
                </ControlSelect>
                <button className={control} aria-pressed={overview} onClick={() => setOverview((v) => !v)}>
                  {t(overview ? "Hide overview" : "Smart overview")}
                </button>
                <button className={control} onClick={exportJSON}>
                  {t("Export JSON")}
                </button>
                <button className={control} onClick={exportCSV}>
                  {t("Export CSV")}
                </button>
              </div>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {[
                  [t("Events scanned"), data.scanned],
                  [t("Dimension keys"), data.keys.length],
                  [t("Groups"), rows.length],
                  [t("Total value"), additive ? total.toLocaleString() : "—"],
                ].map(([label, value]) => (
                  <div key={label} className="rounded border border-border px-2 py-1">
                    <p className="text-[10px] text-fg-muted">{label}</p>
                    <p className="text-sm font-semibold tabular-nums">{value}</p>
                  </div>
                ))}
              </div>
              <details>
                <summary className="cursor-pointer text-xs">{t("Display options")}</summary>
                <label className="text-xs">
                  <ControlInput
                    type="checkbox"
                    checked={autoChart}
                    onChange={(e) => setAutoChart(e.target.checked)}
                  />{" "}
                  {t("Automatic chart selection")}
                </label>
                <div className="flex flex-wrap gap-2 py-1">
                  <label className="text-xs">
                    {t("Chart limit")}{" "}
                    <ControlSelect
                      className={control}
                      value={top}
                      onChange={(e) => setTop(Number(e.target.value))}
                    >
                      {[10, 25, 50, 100].map((n) => (
                        <option key={n}>{n}</option>
                      ))}
                    </ControlSelect>
                  </label>
                  <label className="text-xs">
                    <ControlInput
                      type="checkbox"
                      disabled={!additive}
                      checked={percent && additive}
                      onChange={(e) => setPercent(e.target.checked)}
                    />{" "}
                    {t("Percentage")}
                  </label>
                  <label className="text-xs">
                    {t("Sort by")}{" "}
                    <ControlSelect
                      className={control}
                      value={sortBy}
                      onChange={(e) => setSortBy(e.target.value)}
                    >
                      {["value", "group", "count"].map((k) => (
                        <option key={k} value={k}>
                          {t(k)}
                        </option>
                      ))}
                    </ControlSelect>
                  </label>
                  <button className={control} onClick={() => setAscending((v) => !v)}>
                    {t(ascending ? "Ascending" : "Descending")}
                  </button>
                </div>
              </details>
              {anomalies && (
                <p className="text-xs">
                  {t("Outliers (3 standard deviations)")}: {outliers.size}
                </p>
              )}
              {correlate && (
                <p className="text-xs">
                  {t("Pearson correlation")}: {data.correlation?.toFixed(3) ?? "—"} (n={data.correlation_n})
                </p>
              )}
              {previous && (
                <p className="text-xs">
                  {t("Previous period")}: {previous.matched} · {t("Matched events")}: {data.matched}
                  {previous.truncated ? " · " + t("Partial results: analysis limits reached") : ""}
                </p>
              )}
              {comparisonError && <Notice tone="danger">{t("Comparison or drill-down failed")}</Notice>}
              {overview && (
                <div className="grid gap-2 lg:grid-cols-2">
                  <section className="min-w-0 rounded border border-border p-2">
                    <h2 className="text-xs font-semibold">{t("Leading groups")}</h2>
                    {concentration !== null && (
                      <p className="text-xs text-fg-muted">
                        {t("Top three share of displayed results")}: {formatNumber(concentration)}%
                      </p>
                    )}
                    <div className="h-48" dir="ltr">
                      <ResponsiveContainer width="100%" height="100%">
                        <BarChart data={overviewRows} layout="vertical">
                          <XAxis
                            type="number"
                            tickFormatter={formatAxis}
                            tick={{ fontSize: 10, fill: "#94a3b8" }}
                          />
                          <YAxis
                            type="category"
                            dataKey="label"
                            width={100}
                            tickFormatter={shortLabel}
                            tick={{ fontSize: 10, fill: "#94a3b8" }}
                          />
                          <Tooltip
                            {...tooltipProps}
                            formatter={(v) => [
                              typeof v === "number" ? formatNumber(v) : String(v),
                              t(operation),
                            ]}
                          />
                          <Bar dataKey="value" fill="#6366f1" maxBarSize={18} />
                        </BarChart>
                      </ResponsiveContainer>
                    </div>
                  </section>
                  <section className="min-w-0 rounded border border-border p-2">
                    <h2 className="text-xs font-semibold">{t("Dimension presence in scanned events")}</h2>
                    <div className="h-48" dir="ltr">
                      <ResponsiveContainer width="100%" height="100%">
                        <BarChart data={coverageRows} layout="vertical">
                          <XAxis
                            type="number"
                            tickFormatter={formatAxis}
                            tick={{ fontSize: 10, fill: "#94a3b8" }}
                          />
                          <YAxis
                            type="category"
                            dataKey="label"
                            width={100}
                            tickFormatter={shortLabel}
                            tick={{ fontSize: 10, fill: "#94a3b8" }}
                          />
                          <Tooltip
                            {...tooltipProps}
                            formatter={(v, n) => [
                              typeof v === "number" ? formatNumber(v) : String(v),
                              String(n),
                            ]}
                          />
                          <Bar dataKey="value" name={t("Present")} fill="#64748b" maxBarSize={12} />
                          <Bar dataKey="numeric" name={t("Numeric")} fill="#14b8a6" maxBarSize={12} />
                        </BarChart>
                      </ResponsiveContainer>
                    </div>
                  </section>
                </div>
              )}
              {discover && (
                <details open className="rounded border border-border p-2 text-xs">
                  <summary className="font-medium cursor-pointer">{t("Discovered correlations")}</summary>
                  <p className="text-fg-muted">
                    {t("Exploratory associations, not causation")} ·{" "}
                    {formatNumber(data.association_scanned || 0)} {t("Events scanned")}
                  </p>
                  {!data.associations?.length && <p>{t("No eligible numeric pairs")}</p>}
                  {data.associations?.map((a) => (
                    <div key={JSON.stringify([a.x, a.y])} className="flex flex-wrap items-center gap-2 py-1">
                      <span className="flex-1">
                        {a.x} ↔ {a.y}
                      </span>
                      <span className="tabular-nums">
                        r={a.r.toFixed(3)} · n={a.n}
                      </span>
                      <button
                        className={control}
                        onClick={() => {
                          setMetric(a.x);
                          setCorrelate(a.y);
                          setOperation("avg");
                          setDiscover(false);
                        }}
                      >
                        {t("Inspect")}
                      </button>
                    </div>
                  ))}
                </details>
              )}
              {changes.length > 0 && (
                <details open className="rounded border border-border p-2 text-xs">
                  <summary className="cursor-pointer font-medium">{t("Largest observed changes")}</summary>
                  {netChange !== null && (
                    <p className="py-1">
                      {t("Net change")}: <strong>{formatNumber(netChange)}</strong> ·{" "}
                      {t("Total absolute movement")}: {formatNumber(grossChange)}
                    </p>
                  )}
                  {changes.slice(0, 5).map((c) => (
                    <div
                      key={JSON.stringify([c.row.group, c.row.split])}
                      className="flex flex-wrap items-center gap-2 py-1"
                    >
                      <span>
                        {c.row.group} {c.row.split}
                      </span>
                      <strong>
                        {c.delta > 0 ? "+" : ""}
                        {formatNumber(c.delta)}{" "}
                        {c.relative !== null ? " (" + formatNumber(c.relative) + "%)" : ""}
                      </strong>
                      <span className="text-fg-muted">
                        {formatNumber(c.before)} → {formatNumber(c.after)} {c.status ? t(c.status) : ""}
                      </span>
                      {canDecompose && grossChange > 0 && (
                        <span>
                          {formatNumber((Math.abs(c.delta) / grossChange) * 100)}% {t("of absolute movement")}
                        </span>
                      )}
                      <button className={control} onClick={() => focusRow(c.row)}>
                        {t("Focus group")}
                      </button>
                    </div>
                  ))}
                  <p className="text-fg-muted">
                    {t("Observed differences, not statistical significance or causation")}
                  </p>
                </details>
              )}
              {leading && (
                <div className="flex flex-wrap items-center gap-2 rounded border border-border p-2 text-xs">
                  <span>
                    {t("Leading group")}: <strong>{leading.group}</strong> ·{" "}
                    {formatNumber((leading.value / total) * 100)}%
                  </span>
                  <button className={control} onClick={() => focusRow(leading)}>
                    {t("Focus group")}
                  </button>
                </div>
              )}
              {validRows < rows.length && (
                <p className="text-xs text-fg-muted">
                  {t("Groups with numeric values")}: {validRows}/{rows.length}
                </p>
              )}
              {data.execution && (
                <p className="text-xs text-fg-muted">
                  {t("Execution mode")}: {t(data.execution)}
                </p>
              )}
              {data.truncated && (
                <p role="status" className="rounded border border-amber-500/50 bg-amber-500/10 p-2 text-xs">
                  {t("Partial results: analysis limits reached")} ·{" "}
                  {t("Insights may not represent the entire time range")}
                </p>
              )}
              {!data.truncated && data.scanned === 0 && (
                <p role="status" className="text-xs text-fg-muted">
                  {t("No events in this scope")}
                </p>
              )}
              {rows.length > top && view !== "Table" && (
                <p className="text-xs text-fg-muted">
                  {t("Chart display limit")}: {top} / {rows.length}
                </p>
              )}
              {new Set(rows.map((r) => r.split)).size > 12 &&
                ["Stacked bar", "Pivot", "Heatmap", "Line chart"].includes(view) && (
                  <p className="text-xs text-fg-muted">{t("Only 12 split series are displayed")}</p>
                )}
              {!group && !timeBucket && <p className="text-xs">{t("Select dimension")}</p>}
              {["Bar chart", "Line chart", "Pie chart", "Stacked bar"].includes(view) && (
                <div className="h-72 min-w-0 rounded-lg border border-border p-2" dir="ltr">
                  <ResponsiveContainer width="100%" height="100%">
                    {view === "Stacked bar" ? (
                      <BarChart data={pivot}>
                        <XAxis
                          dataKey="label"
                          tickFormatter={shortLabel}
                          tick={{ fontSize: 10, fill: "#94a3b8" }}
                          minTickGap={20}
                          tickLine={false}
                        />
                        <YAxis
                          tickFormatter={formatAxis}
                          tick={{ fontSize: 11, fill: "#94a3b8" }}
                          tickLine={false}
                          width={55}
                        />
                        <Tooltip
                          {...tooltipProps}
                          formatter={(value, name) => [
                            typeof value === "number"
                              ? formatNumber(value) + (percent && additive ? "%" : "")
                              : String(value),
                            String(name),
                          ]}
                        />
                        <Legend wrapperStyle={{ fontSize: 11 }} />
                        {series.map((s, i) => (
                          <Bar
                            key={i}
                            dataKey={"s" + i}
                            name={s || t("Total value")}
                            stackId={additive ? "a" : undefined}
                            fill={colors[i % colors.length]}
                          />
                        ))}
                      </BarChart>
                    ) : view === "Bar chart" ? (
                      <BarChart data={chart}>
                        <XAxis
                          dataKey="label"
                          tickFormatter={shortLabel}
                          tick={{ fontSize: 10, fill: "#94a3b8" }}
                          minTickGap={20}
                          tickLine={false}
                        />
                        <YAxis
                          tickFormatter={formatAxis}
                          tick={{ fontSize: 11, fill: "#94a3b8" }}
                          tickLine={false}
                          width={55}
                        />
                        <Tooltip
                          {...tooltipProps}
                          formatter={(value) => [
                            typeof value === "number"
                              ? formatNumber(value) + (percent && additive ? "%" : "")
                              : String(value),
                            t(operation),
                          ]}
                        />
                        <Bar
                          dataKey="value"
                          name={t(operation)}
                          fill="#6366f1"
                          radius={[4, 4, 0, 0]}
                          maxBarSize={48}
                        />
                      </BarChart>
                    ) : view === "Line chart" ? (
                      <LineChart data={timeBucket ? pivot : chart}>
                        <XAxis
                          dataKey="label"
                          tickFormatter={shortLabel}
                          tick={{ fontSize: 10, fill: "#94a3b8" }}
                          minTickGap={20}
                          tickLine={false}
                        />
                        <YAxis
                          tickFormatter={formatAxis}
                          tick={{ fontSize: 11, fill: "#94a3b8" }}
                          tickLine={false}
                          width={55}
                        />
                        <Tooltip
                          {...tooltipProps}
                          formatter={(value, name) => [
                            typeof value === "number"
                              ? formatNumber(value) + (percent && additive ? "%" : "")
                              : String(value),
                            String(timeBucket ? name : t(operation)),
                          ]}
                        />
                        {timeBucket ? (
                          series.map((s, i) => (
                            <Line
                              key={s}
                              dataKey={"s" + i}
                              name={s || t(operation)}
                              stroke={colors[i % colors.length]}
                              strokeWidth={2}
                              dot={false}
                              connectNulls={false}
                            />
                          ))
                        ) : (
                          <Line
                            dataKey="value"
                            stroke="#6366f1"
                            strokeWidth={2}
                            dot={chart.length <= 25}
                            activeDot={{ r: 5 }}
                          />
                        )}
                      </LineChart>
                    ) : (
                      <PieChart>
                        <Tooltip
                          {...tooltipProps}
                          formatter={(value) => [
                            typeof value === "number"
                              ? formatNumber(value) + (percent && additive ? "%" : "")
                              : String(value),
                            t(operation),
                          ]}
                        />
                        <Pie
                          innerRadius="45%"
                          outerRadius="80%"
                          paddingAngle={1}
                          data={chart.filter((r) => r.value > 0)}
                          dataKey="value"
                          nameKey="label"
                          fill="#6366f1"
                        >
                          {chart
                            .filter((r) => r.value > 0)
                            .map((r, i) => (
                              <Cell key={i} fill={colors[i % colors.length]} />
                            ))}
                        </Pie>
                      </PieChart>
                    )}
                  </ResponsiveContainer>
                </div>
              )}
              {["Pivot", "Heatmap"].includes(view) && (
                <div className="max-h-80 overflow-auto">
                  <table className="w-full text-xs">
                    <thead>
                      <tr>
                        <th>{group || t("Time bucket")}</th>
                        {series.map((s) => (
                          <th key={s} className="px-2 py-1">
                            {s || t("Total value")}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {pivotGroups.map((g) => (
                        <tr key={g}>
                          <th className="text-start">{g}</th>
                          {series.map((s) => {
                            const r = lookup.get(JSON.stringify([g, s]));
                            return (
                              <td
                                key={s}
                                className="px-2 py-1 text-end tabular-nums"
                                style={
                                  view === "Heatmap" && r
                                    ? {
                                        backgroundColor:
                                          "rgba(99,102,241," + (Math.abs(r.value) / maxAbs) * 0.55 + ")",
                                      }
                                    : undefined
                                }
                              >
                                {r && isValid(r) ? formatNumber(r.value) : "—"}
                              </td>
                            );
                          })}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              {view !== "Table" && (
                <button className={control} onClick={() => setShowTable((v) => !v)}>
                  {t(showTable ? "Hide result table" : "Show result table")}
                </button>
              )}
              {(view === "Table" || showTable) && (
                <>
                  <div className="max-h-[55vh] overflow-auto">
                    <table className="w-full text-xs">
                      <thead className="sticky top-0 bg-surface">
                        <tr>
                          {[
                            timeBucket ? t("Time bucket") : group,
                            split,
                            operation,
                            "count",
                            "Valid values",
                            ...(compare ? [t("Previous period"), t("Change")] : []),
                            ...(comparisonTenant ? [t("Comparison tenant")] : []),
                            t("Inspect"),
                          ].map((k, i) => (
                            <th className="border-b border-border px-2 py-1 text-start" key={i}>
                              {t(k)}
                            </th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {ordered.slice(currentPage * 25, currentPage * 25 + 25).map((r, i) => (
                          <tr
                            key={i}
                            className={
                              outliers.has(JSON.stringify([r.group, r.split])) ? "bg-amber-500/10" : undefined
                            }
                          >
                            {[
                              r.group,
                              r.split,
                              percent && additive && total !== 0
                                ? ((r.value / total) * 100).toFixed(2) + "%"
                                : r.valid === 0 && !["count", "distinct", "missing"].includes(operation)
                                  ? "—"
                                  : r.value,
                              r.count,
                              r.valid,
                              ...(compare
                                ? [
                                    previousLookup.get(JSON.stringify([r.group, r.split])) ?? "—",
                                    previousLookup.has(JSON.stringify([r.group, r.split]))
                                      ? (
                                          r.value - previousLookup.get(JSON.stringify([r.group, r.split]))!
                                        ).toFixed(2)
                                      : "—",
                                  ]
                                : []),
                              ...(comparisonTenant
                                ? [tenantLookup.get(JSON.stringify([r.group, r.split])) ?? "—"]
                                : []),
                            ].map((v, j) => (
                              <td
                                key={j}
                                title={String(v)}
                                className="max-w-48 truncate border-b border-border px-2 py-1"
                              >
                                {v}
                              </td>
                            ))}
                            <td>
                              <button
                                className={control}
                                onClick={() => setDrill({ group: r.group, split: r.split })}
                              >
                                {t("Inspect")}
                              </button>
                              <button className={control + " ms-1"} onClick={() => focusRow(r)}>
                                {t("Focus group")}
                              </button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <div className="flex items-center gap-2 text-xs">
                    <button
                      className={control}
                      disabled={currentPage === 0}
                      onClick={() => setPage(currentPage - 1)}
                    >
                      {t("Previous")}
                    </button>
                    <span>
                      {currentPage + 1} / {Math.max(1, Math.ceil(rows.length / 25))}
                    </span>
                    <button
                      className={control}
                      disabled={(currentPage + 1) * 25 >= rows.length}
                      onClick={() => setPage(currentPage + 1)}
                    >
                      {t("Next")}
                    </button>
                  </div>
                </>
              )}
              {drill && (
                <details open>
                  <summary>
                    {t("Matching events")} · {drill.group}{" "}
                    <button className={control} onClick={() => setDrill(null)}>
                      ×
                    </button>
                  </summary>
                  <pre className="max-h-64 overflow-auto text-xs">
                    {JSON.stringify(drillData?.events || [], null, 2)}
                  </pre>
                </details>
              )}
            </section>
          )}
        </>
      )}
    </main>
  );
}
