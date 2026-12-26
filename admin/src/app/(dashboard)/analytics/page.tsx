"use client";
import { useConfirm } from "@/components/useConfirm";
import { Tabs, Dialog, PageHeader, Section, ControlInput, Notice, SmartSelect as ControlSelect, Button, Card, Combobox, JsonView } from "@/components/DesignSystem";


import { parsePageViewRoutes } from "@/lib/page-view-routes";
import { SavedReportRename } from "@/components/SavedReportRename";
import { SavedReportShare, SharedReportGate } from "@/components/SharedReportGate";
import { parseSharedReport } from "@/lib/shared-report";
import { translate, useLanguage } from "@/components/LanguageContext";
import { IntelligenceTags } from "@/components/IntelligenceTags";
import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { api, Event, GraphResult, Question, Tenant } from "@/lib/api";
import { LineTrend, BarBreakdown, AreaTrend, PieBreakdown } from "@/components/Chart";
import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";
import Link from "next/link";

type Panel = {
  id: string;
  title: string;
  eventNames: string[];
  chart: "line" | "area" | "bar" | "pie" | "table";
  result?: GraphResult;
  events?: Event[];
};
const groupingOptions = [
  { value: "auto", label: "Auto time buckets" },
  { value: "minute", label: "By minute" },
  { value: "hour", label: "By hour" },
  { value: "day", label: "By day" },
  { value: "dim:country", label: "Event dimension: country" },
  { value: "dim:region", label: "Event dimension: region" },
  { value: "dim:city", label: "Event dimension: city" },
  { value: "dim:device", label: "Event dimension: device" },
  { value: "dim:campaign", label: "Event dimension: campaign" },
];
function autoGrouping(hours: string): "minute" | "hour" | "day" {
  const value = Number(hours);
  return value <= 6 ? "minute" : value <= 168 ? "hour" : "day";
}
function dimensionValue(raw: string, key: string): string {
  try {
    const value = JSON.parse(raw || "{}")[key];
    return value === undefined || value === null || value === "" ? "(unknown)" : String(value);
  } catch {
    return "(unknown)";
  }
}
function AdvancedAnalytics() {
  const router = useRouter();
  const { tenantId: globalTenant, setTenantId: setGlobalTenant, loading: scopeLoading } = useTenant();
  const { hours, from: globalFrom, to: globalTo } = useTimeRange();
  const timeRangeLabel = formatTimeRange(hours);
  void timeRangeLabel;
  const urlParams = typeof window !== "undefined" ? new URLSearchParams(window.location.search) : null;

  const [tenants, setTenants] = useState<Tenant[]>([]),
    [tenant, setTenant] = useState(globalTenant);
  const [events, setEvents] = useState<string[]>([]),
    [query, setQuery] = useState(""),
    [selected, setSelected] = useState<string[]>(
      () => urlParams?.get("events")?.split(",").filter(Boolean) || [],
    ),
    [chart, setChart] = useState(() => urlParams?.get("chart") || "line"),
    [aggregation, setAggregation] = useState(() => urlParams?.get("aggregation") || "count"),
    [groupBy, setGroupBy] = useState(() => urlParams?.get("group") || "auto");
  const [panels, setPanels] = useState<Panel[]>([
      { id: "main", title: "Event volume", eventNames: [], chart: "line" },
    ]),
    [refresh, setRefresh] = useState(false),
    [error, setError] = useState(""),
    [queryLoading, setQueryLoading] = useState(false);
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    api.tenants
      .list()
      .then(setTenants)
      .catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    setTenant(globalTenant);
  }, [globalTenant]);
  useEffect(() => {
    const params = new URLSearchParams();
    if (tenant) params.set("tenant", tenant);
    if (selected.length) params.set("events", selected.join(","));
    params.set("time_hours", hours);
    params.set("chart", chart);
    params.set("aggregation", aggregation);
    params.set("group", groupBy);
    router.replace(`/analytics?${params.toString()}`, { scroll: false });
  }, [tenant, selected, hours, chart, aggregation, groupBy, router]);
  const loadEventOptions = useCallback(
    async (q: string) => {
      if (scopeLoading || !globalTo) return;
      try {
        const options = await api.eventOptions(tenant, q, q === "", { from_ts: globalFrom, to_ts: globalTo });
        setEvents((Array.isArray(options) ? options : []).map((x) => x.value));
      } catch (e) {
        setError((e as Error).message);
      }
    },
    [tenant, scopeLoading, globalFrom, globalTo],
  );
  const panelsRef = useRef(panels);
  useEffect(() => {
    panelsRef.current = panels;
  }, [panels]);
  const inFlight = useRef(new Set<string>());
  const loadPanel = useCallback(
    async (panel: Panel) => {
      if (scopeLoading || !globalTo || !panel.eventNames.length) return;
      if (inFlight.current.has(panel.id)) return;
      inFlight.current.add(panel.id);
      setQueryLoading(true);
      try {
        const now = globalTo,
          from = globalFrom,
          effectiveGroup = groupBy === "auto" ? autoGrouping(hours) : groupBy;
        const bucketName = effectiveGroup === "minute" ? "minute" : effectiveGroup === "hour" ? "hour" : "";
        // Bound concurrency across event names; preserve per-event query semantics.
        const data: Event[][] = [];
        const bucketData: Awaited<ReturnType<typeof api.analytics.buckets>>[] = [];
        for (let i = 0; i < panel.eventNames.length; i += 4) {
          const batch = panel.eventNames.slice(i, i + 4);
          const [rows, points] = await Promise.all([
            Promise.all(
              batch.map((name) =>
                api.events.list({
                  tenant_id: tenant,
                  event_name: name,
                  from_ts: from,
                  to_ts: now,
                  sort: "desc",
                  limit: bucketName ? 100 : 500,
                  offset: 0,
                }),
              ),
            ),
            aggregation === "count" && bucketName
              ? Promise.all(
                  batch.map((name) =>
                    api.analytics.buckets(tenant, {
                      event_name: name,
                      bucket: bucketName as "minute" | "hour",
                      from_ts: from,
                      to_ts: now,
                    }),
                  ),
                )
              : Promise.resolve([]),
          ]);
          data.push(...rows);
          bucketData.push(...points);
        }
        const flat = data.flat(),
          buckets = new Map<string, Set<string>>();
        const counts = new Map<string, number>();
        if (bucketData.length) {
          bucketData.flat().forEach((point) => {
            const date = new Date(point.bucket),
              key =
                effectiveGroup === "minute"
                  ? date.toISOString().slice(0, 16)
                  : date.toISOString().slice(0, 13) + ":00";
            counts.set(key, (counts.get(key) ?? 0) + point.count);
          });
        }
        if (!bucketData.length)
          flat.forEach((e) => {
            const date = new Date(e.ClientTS),
              key = effectiveGroup.startsWith("dim:")
                ? dimensionValue(e.Dims, effectiveGroup.slice(4))
                : effectiveGroup === "minute"
                  ? date.toISOString().slice(0, 16)
                  : effectiveGroup === "hour"
                    ? date.toISOString().slice(0, 13) + ":00"
                    : date.toISOString().slice(0, 10);
            if (!buckets.has(key)) buckets.set(key, new Set());
            buckets.get(key)!.add(aggregation === "unique_sessions" ? e.SessionID : e.EventID);
          });
        const points = (
          bucketData.length ? [...counts] : [...buckets].map(([key, values]) => [key, values.size] as const)
        )
          .sort(([a], [b]) => a.localeCompare(b))
          .map(([label, value]) => ({ label, value }));
        setPanels((current) =>
          current.map((p) =>
            p.id === panel.id
              ? {
                  ...p,
                  events: flat,
                  result: { question: {} as Question, from_ts: from, to_ts: now, points },
                }
              : p,
          ),
        );
      } catch (e) {
        setError((e as Error).message);
      } finally {
        inFlight.current.delete(panel.id);
        setQueryLoading(inFlight.current.size > 0);
      }
    },
    [aggregation, groupBy, hours, tenant, globalFrom, globalTo, scopeLoading],
  );
  useEffect(() => {
    void loadEventOptions("");
  }, [loadEventOptions, tenant]);
  useEffect(() => {
    if (!refresh || !panels.length) return;
    const t = window.setInterval(() => {
      if (document.visibilityState === "visible") panelsRef.current.forEach(loadPanel);
    }, 60000);
    return () => window.clearInterval(t);
  }, [loadPanel, panels.length, refresh]);
  useEffect(() => {
    panelsRef.current.forEach((panel) => {
      if (panel.eventNames.length) void loadPanel(panel);
    });
  }, [loadPanel]);
  function addEvent(v: string) {
    if (v && !selected.includes(v)) {
      setSelected([...selected, v]);
      setQuery("");
    }
  }
  useEffect(() => {
    if (scopeLoading || !globalTo || !selected.length || panels[0]?.eventNames.length) return;
    const panel: Panel = {
      id: "main",
      title: selected.join(" + "),
      eventNames: selected,
      chart: chart as Panel["chart"],
    };
    setPanels([panel]);
    loadPanel(panel);
  }, [chart, loadPanel, panels, selected, tenant, scopeLoading, globalTo]);
  function runQuery() {
    if (!selected.length || queryLoading) return;
    const panel = {
      id: "main",
      title: selected.join(" + "),
      eventNames: selected,
      chart: chart as Panel["chart"],
    };
    setPanels([panel]);
    setTimeout(() => loadPanel(panel), 0);
  }
  function addPanel() {
    if (!selected.length) return;
    const panel = {
      id: `panel-${Date.now()}`,
      title: selected.join(" + "),
      eventNames: selected,
      chart: chart as Panel["chart"],
    };
    setPanels((current) => [...current, panel]);
    void loadPanel(panel);
  }
  function removePanel(id: string) {
    if (panels.length === 1) return;
    setPanels((current) => current.filter((panel) => panel.id !== id));
  }
  function queryString() {
    const params = new URLSearchParams({
      tenant,
      events: selected.join(","),
      time_hours: hours,
      chart,
      aggregation,
      group: groupBy,
      panels: JSON.stringify(
        panels.map(({ id, title, eventNames, chart }) => ({ id, title, eventNames, chart })),
      ),
    });
    return params.toString();
  }
  async function copyShareLink() {
    try {
      await navigator.clipboard.writeText(`${window.location.origin}/analytics?${queryString()}`);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      setError("Could not copy the share link");
    }
  }
  const matchingEvents = panels.flatMap((p) => p.events || []);
  const sessions = new Map<string, Set<string>>();
  matchingEvents.forEach((event) => {
    const key = event.SessionID || event.EventID;
    if (!sessions.has(key)) sessions.set(key, new Set());
    sessions.get(key)!.add(event.EventName);
  });
  const convertedSessions = [...sessions.values()].filter((names) =>
    selected.every((name) => names.has(name)),
  ).length;
  const conversionRate = sessions.size ? Math.round((convertedSessions / sessions.size) * 100) : 0;
  return (
    <div>
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <PageHeader
            title={<>Analytics</>}
            description={<>Build, save, monitor, and explore event queries in one workspace.</>}
          />
        </div>
        <div className="flex gap-2">
          <button
            onClick={() => setRefresh(!refresh)}
            className="rounded border border-border px-3 py-2 text-sm"
          >
            {refresh ? "Auto-refresh on" : "Auto-refresh off"}
          </button>
          <Button
            variant="primary"
            onClick={() => panels.forEach(loadPanel)}
            disabled={queryLoading}
            className="rounded bg-accent px-3 py-2 text-sm text-accent-fg disabled:opacity-50"
          >
            {queryLoading ? "Loading…" : "Refresh now"}
          </Button>
        </div>
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <Section title="Query builder" className="mt-6">
        <div className="grid gap-3 p-5 md:grid-cols-3">
          <Combobox
            value={tenant}
            onChange={(value) => {
              setTenant(value);
              setGlobalTenant(value);
            }}
            options={tenants.map((t) => ({ value: t.ID, label: t.Name }))}
            placeholder="Tenant"
          />
          <Combobox
            value={query}
            onChange={(v) => {
              if (events.includes(v)) addEvent(v);
              else setQuery(v);
              loadEventOptions(v);
            }}
            onSearch={loadEventOptions}
            options={events.map((value) => ({ value }))}
            placeholder="Search event…"
          />
          <Combobox selectionOnly
            value={chart}
            onChange={(v) => {
              setChart(v);
              setPanels((x) => x.map((p) => ({ ...p, chart: v as Panel["chart"] })));
            }}
            options={[
              { value: "line", label: "Line chart" },
              { value: "area", label: "Area chart" },
              { value: "bar", label: "Bar chart" },
              { value: "pie", label: "Pie chart" },
              { value: "table", label: "Table" },
            ]}
            placeholder="Visualization"
          />
          <Combobox selectionOnly
            value={aggregation}
            onChange={setAggregation}
            options={[
              { value: "count", label: "Count events" },
              { value: "unique_sessions", label: "Unique sessions" },
            ]}
            placeholder="Aggregation"
          />
          <Combobox selectionOnly value={groupBy} onChange={setGroupBy} options={groupingOptions} placeholder="Group by" />
        </div>
        <div className="flex flex-wrap items-center gap-2 px-5 pb-5">
          <span className="text-xs text-fg-muted">Global: {timeRangeLabel}</span>
          {selected.map((x) => (
            <button
              key={x}
              onClick={() => setSelected(selected.filter((y) => y !== x))}
              className="rounded-full bg-accent/10 px-3 py-1 text-xs text-accent"
            >
              {x} ×
            </button>
          ))}
          <Button
            variant="primary"
            disabled={!selected.length || queryLoading}
            onClick={runQuery}
            className="rounded bg-accent px-3 py-2 text-sm text-accent-fg disabled:opacity-50"
          >
            Run query
          </Button>
          <button
            disabled={!selected.length}
            onClick={addPanel}
            className="rounded border border-border px-3 py-2 text-sm disabled:opacity-50"
          >
            Add panel
          </button>
          <button
            disabled={!selected.length}
            onClick={() => void copyShareLink()}
            className="rounded border border-border px-3 py-2 text-sm disabled:opacity-50"
          >
            {copied ? "Link copied" : "Copy share link"}
          </button>
        </div>
      </Section>
      <div className="mt-6 w-full">
        <div className="grid w-full gap-5">
          {panels.map((p) => (
            <Section
              title={p.title}
              action={
                <div className="flex items-center gap-2">
                  <span className="text-xs text-fg-muted">Live panel</span>
                  <button
                    type="button"
                    onClick={() => removePanel(p.id)}
                    disabled={panels.length === 1}
                    className="text-xs text-danger disabled:opacity-30"
                  >
                    Remove
                  </button>
                </div>
              }
              key={p.id}
            >
              <div className="min-h-[460px] p-6">
                {p.result && p.chart === "line" && <LineTrend data={p.result.points} />}{" "}
                {p.result && p.chart === "area" && <AreaTrend data={p.result.points} />}{" "}
                {p.result && p.chart === "bar" && <BarBreakdown data={p.result.points} />}{" "}
                {p.result && p.chart === "pie" && <PieBreakdown data={p.result.points} />}{" "}
                {p.result && p.chart === "table" && (
                  <div className="space-y-2">
                    {p.result.points.map((x) => (
                      <div key={x.label} className="flex justify-between border-b border-border py-2 text-sm">
                        <span>{x.label}</span>
                        <span className="font-medium">{x.value.toLocaleString()}</span>
                      </div>
                    ))}
                  </div>
                )}{" "}
                {!p.result && (
                  <p className="text-sm text-fg-muted">
                    {p.eventNames.length ? "Loading panel…" : "Select events and run a query."}
                  </p>
                )}
                <div className="mt-4 text-xs text-fg-muted">
                  {p.events?.length || 0} matching events · {timeRangeLabel} global window
                </div>
              </div>
            </Section>
          ))}
        </div>
      </div>
      <Section
        title="Conversion breakdown"
        action={<span className="text-xs text-fg-muted">Session based</span>}
        className="mt-6"
      >
        <div className="grid gap-4 p-5 sm:grid-cols-3">
          <div>
            <p className="text-xs text-fg-muted">Sessions in range</p>
            <p className="mt-1 text-2xl font-semibold text-fg">{sessions.size.toLocaleString()}</p>
          </div>
          <div>
            <p className="text-xs text-fg-muted">Completed sequence</p>
            <p className="mt-1 text-2xl font-semibold text-fg">{convertedSessions.toLocaleString()}</p>
          </div>
          <div>
            <p className="text-xs text-fg-muted">Conversion rate</p>
            <p className="mt-1 text-2xl font-semibold text-accent">{conversionRate}%</p>
          </div>
        </div>
        <div className="flex flex-wrap gap-2 px-5 pb-5">
          {selected.map((eventName, index) => (
            <Link
              key={eventName}
              href={`/events?tenant_id=${encodeURIComponent(tenant)}&event_name=${encodeURIComponent(eventName)}`}
              className="rounded-full border border-border px-3 py-1 text-xs text-fg-muted hover:border-accent hover:text-accent"
            >
              {index + 1}. {eventName}
            </Link>
          ))}
        </div>
      </Section>
      <Section title="Recent matching events" className="mt-6">
        <div className="divide-y divide-border">
          {panels
            .flatMap((p) => p.events || [])
            .slice(0, 12)
            .map((e, index) => (
              <div
                key={e.EventID || `${e.EventName}-${e.ClientTS}-${index}`}
                className="flex items-center justify-between px-5 py-3 text-sm"
              >
                <span className="font-medium text-fg">
                  {e.EventID ? (
                    <a
                      href={`/events/${encodeURIComponent(e.EventID)}`}
                      className="text-accent hover:underline"
                    >
                      {e.EventName}
                    </a>
                  ) : (
                    <Link
                      href={`/events?tenant_id=${encodeURIComponent(e.TenantID)}&event_name=${encodeURIComponent(e.EventName)}`}
                      className="text-accent hover:underline"
                    >
                      {e.EventName}
                    </Link>
                  )}
                  <IntelligenceTags tags={e.intelligence_tags} compact />
                </span>
                <span className="text-fg-muted">{new Date(e.ClientTS).toLocaleString()}</span>
                <JsonView value={e.Payload} />
              </div>
            ))}
          {!panels.some((p) => p.events?.length) && (
            <p className="p-5 text-sm text-fg-muted">No matching events loaded.</p>
          )}
        </div>
      </Section>
    </div>
  );
}

const reportTemplates = [
  { name: "Overview", description: "Understand overall activity", pattern: "" },
  {
    name: "Website",
    description: "Page views and clicks",
    pattern: "\\b(page|pageview|view|click|navigation|route)\\b",
  },
  {
    name: "Engagement",
    description: "Interactions and feature usage",
    pattern: "\\b(click|search|view|open|engage|engagement|scroll|share|play|download|interaction)\\b",
  },
  {
    name: "Acquisition",
    description: "Signups and referrals",
    pattern:
      "\\b(signup|sign up|register|registration|referral|referrer|campaign|install|acquisition|subscribe)\\b",
  },
  {
    name: "Commerce",
    description: "Shopping and purchases",
    pattern: "\\b(cart|checkout|check out|purchase|order|payment|refund|transaction|product|basket)\\b",
  },
  { name: "Search", description: "Search activity", pattern: "\\b(search|query|autocomplete|suggestion)\\b" },
  {
    name: "Mobile app",
    description: "App and screen activity",
    pattern: "\\b(app|screen|install|foreground|background|notification|push)\\b",
  },
  { name: "Audience", description: "Discover audience properties", pattern: "" },
  { name: "Technology", description: "Devices, browsers and platforms", pattern: "" },
  { name: "Geography", description: "Countries, regions and cities", pattern: "" },
  { name: "Custom", description: "Choose any tracked event", pattern: "" },
];
type ReportOption = { value: string; count: number; last_ts: number };
function WorkspaceTrend({
  points,
  previous,
  onSelect,
}: {
  points: { label: string; value: number }[];
  previous?: { label: string; value: number }[];
  onSelect: (label: string) => void;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const [mode, setMode] = useState<"line" | "bar">("line");
  const firstLabel = points[0]?.label,
    lastLabel = points[points.length - 1]?.label;
  useEffect(() => setHover(null), [firstLabel, lastLabel, points.length]);
  const max = Math.max(1, ...points.map((p) => p.value), ...(previous ?? []).map((p) => p.value));
  const x = (i: number) => (points.length === 1 ? 400 : 40 + (i * 740) / Math.max(1, points.length - 1));
  const y = (v: number) => 185 - (v / max) * 155;
  const active = hover === null ? null : points[hover];
  const stride = Math.max(1, Math.ceil(points.length / 240));
  const bars = Array.from({ length: Math.ceil(points.length / stride) }, (_, i) => {
    const start = i * stride,
      part = points.slice(start, start + stride);
    return {
      index: start + (part.length - 1) / 2,
      label: part[0].label,
      value: Math.max(...part.map((p) => p.value)),
    };
  });
  const prior = hover === null ? undefined : previous?.[hover];
  const linePath = (series: { label: string; value: number }[]) => {
    const step = Math.max(1, Math.ceil(series.length / 300));
    const indices: number[] = [];
    for (let i = 0; i < series.length; i += step) {
      let lo = i,
        hi = i;
      for (let j = i + 1; j < Math.min(i + step, series.length); j++) {
        if (series[j].value < series[lo].value) lo = j;
        if (series[j].value > series[hi].value) hi = j;
      }
      indices.push(
        ...Array.from(new Set([i, lo, hi, Math.min(i + step - 1, series.length - 1)])).sort((a, b) => a - b),
      );
    }
    return indices.map((i, j) => (j ? "L" : "M") + x(i) + " " + y(series[i].value)).join(" ");
  };
  const priorPath = linePath(previous ?? []);
  const path = linePath(points);
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <p className="text-xs text-fg-muted">
            Events · UTC {mode === "bar" && stride > 1 ? " · peak per displayed group" : ""}{" "}
            {previous?.length ? " · dashed: previous period" : ""}
          </p>
          <p className="text-xl font-semibold tabular-nums">
            {points.reduce((n, p) => n + p.value, 0).toLocaleString()}
          </p>
        </div>
        <div className="flex rounded-lg border border-border p-1">
          {(["line", "bar"] as const).map((m) => (
            <button
              key={m}
              aria-pressed={mode === m}
              onClick={() => setMode(m)}
              className={
                "rounded px-3 py-1 text-xs capitalize " +
                (mode === m ? "bg-accent/10 text-accent" : "text-fg-muted")
              }
            >
              {m}
            </button>
          ))}
        </div>
      </div>
      <div className="relative" onMouseLeave={() => setHover(null)}>
        <svg
          viewBox="0 0 800 215"
          className="w-full overflow-visible text-accent"
          role="img"
          aria-label="Activity trend chart"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            const i = Math.max(
              0,
              Math.min(
                points.length - 1,
                Math.round(
                  ((((e.clientX - r.left) / Math.max(1, r.width)) * 800 - 40) / 740) * (points.length - 1),
                ),
              ),
            );
            if (points[i]) onSelect(points[i].label);
          }}
          onPointerMove={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            if (!points.length || !r.width) return;
            const next = Math.max(
              0,
              Math.min(
                points.length - 1,
                Math.round(((((e.clientX - r.left) / r.width) * 800 - 40) / 740) * (points.length - 1)),
              ),
            );
            setHover((old) => (old === next ? old : next));
          }}
        >
          {[0, 0.25, 0.5, 0.75, 1].map((v) => (
            <g key={v}>
              <line x1="40" x2="780" y1={y(v * max)} y2={y(v * max)} stroke="currentColor" opacity=".12" />
              <text x="34" y={y(v * max) + 4} textAnchor="end" fontSize="10" fill="currentColor">
                {new Intl.NumberFormat(undefined, { notation: "compact", maximumFractionDigits: 1 }).format(
                  v * max,
                )}
              </text>
            </g>
          ))}
          {points.length === 0 ? null : mode === "line" ? (
            <>
              <path
                d={path + " L " + x(points.length - 1) + " 185 L " + x(0) + " 185 Z"}
                fill="currentColor"
                opacity=".08"
              />
              <path d={path} fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinejoin="round" />
            </>
          ) : (
            bars.map((p) => (
              <rect
                key={p.label}
                x={x(p.index) - Math.min(12, 300 / bars.length)}
                y={y(p.value)}
                width={Math.min(24, 600 / bars.length)}
                height={185 - y(p.value)}
                rx="2"
                fill="currentColor"
                opacity=".75"
              />
            ))
          )}
          {previous?.length === points.length && (
            <path
              d={priorPath}
              fill="none"
              stroke="currentColor"
              opacity=".55"
              strokeWidth="2"
              strokeDasharray="5 5"
            />
          )}
          {hover !== null && active && (
            <g>
              <line
                x1={x(hover)}
                x2={x(hover)}
                y1="25"
                y2="185"
                stroke="currentColor"
                strokeDasharray="4 4"
              />
              <circle cx={x(hover)} cy={y(active.value)} r="4" fill="currentColor" />
            </g>
          )}
          {points
            .filter(
              (_, i) =>
                i === 0 || i === points.length - 1 || i % Math.max(1, Math.ceil(points.length / 5)) === 0,
            )
            .map((p) => (
              <text
                key={p.label}
                x={x(points.indexOf(p))}
                y="207"
                fontSize="10"
                textAnchor="middle"
                fill="currentColor"
              >
                {p.label.slice(5)}
              </text>
            ))}
        </svg>
        {active && (
          <div className="pointer-events-none absolute right-2 top-2 rounded-lg border border-border bg-surface-2 px-3 py-2 text-sm shadow-lg">
            <p className="text-xs text-fg-muted">{active.label} UTC</p>
            <p className="font-semibold tabular-nums">{active.value.toLocaleString()} events</p>
            {prior && (
              <p className="text-xs text-fg-muted">
                Previous: {prior.value.toLocaleString()} · {prior.label} UTC
              </p>
            )}
          </div>
        )}
      </div>
      <label className="flex items-center gap-2 text-xs text-fg-muted">
        Inspect time bucket
        <ControlInput
          aria-label="Inspect time bucket"
          type="range"
          disabled={!points.length}
          min={0}
          max={Math.max(0, points.length - 1)}
          value={Math.min(hover ?? 0, Math.max(0, points.length - 1))}
          onFocus={() => setHover((i) => (i === null ? 0 : Math.min(i, Math.max(0, points.length - 1))))}
          onChange={(e) => setHover(Number(e.target.value))}
          className="flex-1"
        />
        <button
          disabled={!active}
          onClick={() => {
            if (active) onSelect(active.label);
          }}
          className="rounded border border-border px-2 py-1 disabled:opacity-40"
        >
          Select
        </button>
      </label>
    </div>
  );
}
function MetricSparkline({ values }: { values: number[] }) {
  if (values.length < 2) return null;
  const stride = Math.max(1, Math.ceil(values.length / 48));
  const sampled: number[] = [];
  for (let i = 0; i < values.length; i += stride) {
    const part = values.slice(i, i + stride);
    sampled.push(part.reduce((a, b) => a + b, 0) / part.length);
  }
  const lo = Math.min(0, ...sampled),
    hi = Math.max(0, ...sampled),
    span = Math.max(1, hi - lo);
  const y = (v: number) => 30 - ((v - lo) / span) * 26;
  const path = sampled
    .map((v, i) => (i ? "L" : "M") + (2 + (i * 76) / Math.max(1, sampled.length - 1)) + " " + y(v))
    .join(" ");
  return (
    <svg viewBox="0 0 80 34" className="h-8 w-20 shrink-0 text-accent" aria-hidden="true">
      <line x1="2" x2="78" y1={y(0)} y2={y(0)} stroke="currentColor" opacity=".2" />
      <path
        d={path}
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}
const EMPTY_PAGE_ROUTES: string[] = [];

function TopPageViews({
  tenantId,
  from,
  to,
  revision,
}: {
  tenantId: string;
  from: number;
  to: number;
  revision: number;
}) {
  const [mode, setMode] = useState("@smart_path");
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [routeSettings, setRouteSettings] = useState<{ tenant: string; routes: string[] }>({ tenant: "", routes: [] });
  const routes = routeSettings.tenant === tenantId ? routeSettings.routes : EMPTY_PAGE_ROUTES;
  const [routeOpen, setRouteOpen] = useState(false);
  const [routeDraft, setRouteDraft] = useState("");
  useEffect(() => {
    try {
      const stored = localStorage.getItem("eye.page-view-routes." + tenantId);
      setRouteSettings({ tenant: tenantId, routes: parsePageViewRoutes(stored ?? "") ?? [] });
    } catch { setRouteSettings({ tenant: tenantId, routes: [] }); }
  }, [tenantId]);
  const parsedRoutes = parsePageViewRoutes(routeDraft);
  const scope = JSON.stringify([tenantId, from, to, routes]);
  const [drill, setDrill] = useState<{ scope: string; group: string } | null>(null);
  const parent = drill?.scope === scope && mode === "@smart_path" ? drill.group : undefined;
  const [result, setResult] = useState<{
    key: string;
    rows: { group: string; value: number; users?: number; sessions?: number }[];
    truncated?: boolean;
    matched?: number;
    error?: string;
  }>();
  const key = JSON.stringify([tenantId, from, to, revision, mode, parent, routes]);
  useEffect(() => {
    if (!tenantId || !to) return;
    const controller = new AbortController();
    fetch("/api/proxy/query-explorer?mode=dimensions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: controller.signal,
      body: JSON.stringify({
        tenant_id: tenantId,
        from_ts: from,
        to_ts: to,
        types: ["page_view"],
        operation: "count",
        group: parent ? "@path" : mode,
        full_range: true,
        page_view_details: true,
        page_view_parent: parent,
        page_view_routes: mode === "@smart_path" ? routes : [],
      }),
    })
      .then(async (r) => {
        if (!r.ok) throw Error("Page views unavailable");
        return r.json();
      })
      .then((r) => {
        if (!controller.signal.aborted)
          setResult({ key, rows: r.rows ?? [], truncated: r.truncated, matched: r.matched });
      })
      .catch(() => {
        if (!controller.signal.aborted) setResult({ key, rows: [], error: "Page views unavailable" });
      });
    return () => controller.abort();
  }, [key, tenantId, from, to, mode, parent, routes]);
  const current = result?.key === key ? result : undefined;
  const rows = (current?.rows ?? [])
    .filter((r) => r.group !== "(missing)")
    .sort((a, b) => b.value - a.value || a.group.localeCompare(b.group))
    .slice(0, 10);
  return (
    <Section
      title={t("Top page views")}
      action={
        <ControlSelect
          aria-label={t("Page grouping")}
          className="rounded border border-border bg-surface-2 p-2 text-sm"
          value={mode}
          onChange={(e) => { setMode(e.target.value); setDrill(null); }}
        >
          <option value="@smart_path">{t("Smart path")}</option>
          <option value="@path">{t("Exact path")}</option>
          <option value="@page">{t("Page title")}</option>
        </ControlSelect>
      }
    >
      <div className="space-y-3 p-4">
        <p className="text-xs text-fg-muted">
          {t("Page views in the selected time range. Smart paths group numeric IDs and UUIDs; page titles fall back to paths.")}
        </p>
        {mode === "@smart_path" && <Button variant="secondary" onClick={() => {
          setRouteDraft(routes.join("\n")); setRouteOpen(true);
        }}>{t("Edit route templates")}</Button>}
        {routeOpen && <Dialog title={t("Edit route templates")} onClose={() => setRouteOpen(false)}>
          <div className="space-y-3">
            <p className="text-sm text-fg-muted">{t("Enter one path per line. Use :name for a variable segment. The first matching template wins. Saved in this browser for this tenant.")}</p>
            <textarea aria-label={t("Route templates")} className="w-full rounded border border-border bg-surface p-3 font-mono text-sm" rows={6}
              value={routeDraft} onChange={(e) => setRouteDraft(e.target.value)} placeholder="/products/:product" />
            {!parsedRoutes && <Notice tone="danger">{t("Invalid or duplicate route template")}</Notice>}
            <Button disabled={!parsedRoutes} onClick={() => {
              if (!parsedRoutes) return;
              setRouteSettings({ tenant: tenantId, routes: parsedRoutes }); setDrill(null); setRouteOpen(false);
              try { localStorage.setItem("eye.page-view-routes." + tenantId, parsedRoutes.join("\n")); } catch {}
            }}>{t("Apply")}</Button>
          </div>
        </Dialog>}
        {parent && <button type="button" className="text-sm text-accent" onClick={() => setDrill(null)}>
          ← {t("Back to smart paths")} · <bdi>{parent}</bdi>
        </button>}
        {!current ? (
          <p className="text-sm text-fg-muted">{t("Loading page views…")}</p>
        ) : current.error ? (
          <Notice tone="danger">{t(current.error)}</Notice>
        ) : !rows.length ? (
          <p className="text-sm text-fg-muted">{t("No page views with a recorded page or path.")}</p>
        ) : (
          rows.map((r) => (
            <div key={r.group}>
              <div className="flex justify-between gap-3 text-sm">
                {mode === "@smart_path" && !parent ? (
                  <button type="button" className="min-w-0 break-all text-start text-accent hover:underline"
                    onClick={() => setDrill({ scope, group: r.group })}>{r.group}</button>
                ) : <span className="min-w-0 break-all">{r.group}</span>}
                <span className="shrink-0 tabular-nums">{r.value.toLocaleString(language)}</span>
              </div>
              <p className="text-xs text-fg-muted">
                {t("Identified users")}: {(r.users ?? 0).toLocaleString(language)} · {t("Sessions")}: {(r.sessions ?? 0).toLocaleString(language)}
              </p>
              <div className="mt-1 h-1.5 rounded bg-surface-2">
                <div
                  className="h-full rounded bg-accent"
                  style={{ width: (100 * r.value) / rows[0].value + "%" }}
                />
              </div>
            </div>
          ))
        )}
        {current?.truncated && (
          <p role="status" className="text-xs text-fg-muted">
            {t("Partial results: query limits reached.")}
          </p>
        )}
      </div>
    </Section>
  );
}

function GuidedAnalytics({
  initialReport,
  onAdvanced,
}: { initialReport?: string; onAdvanced?: () => void } = {}) {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const { tenantId, loading: scopeLoading } = useTenant();
  const { hours, from, to } = useTimeRange();
  const [template, setTemplate] = useState("Overview");
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [settingsTab, setSettingsTab] = useState("layout");
  const [mappingDraft, setMappingDraft] = useState<string[]>([]);
  const [mappingTemplate, setMappingTemplate] = useState("Website");
  const [mappingSearch, setMappingSearch] = useState("");
  const [eventSearch, setEventSearch] = useState("");
  const [eventLimit, setEventLimit] = useState(10);
  const [eventSort, setEventSort] = useState("volume");
  const [event, setEvent] = useState("");
  const [revision, setRevision] = useState(0);
  const [live, setLive] = useState(false);
  useEffect(() => {
    if (!live) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") setRevision((x) => x + 1);
    }, 30000);
    return () => window.clearInterval(timer);
  }, [live]);
  const [compare, setCompare] = useState(true);
  const [dimension, setDimension] = useState("");
  const [discover, setDiscover] = useState(false);
  const [widgets, setWidgets] = useState(["trend", "insights", "events", "dimensions"]);
  const showDimensions = widgets.includes("dimensions");
  useEffect(() => {
    setDimension("");
    setEvent("");
    setDiscover(false);
    setMappingDraft([]);
    setMappingSearch("");
    setEventSearch("");
    setEventLimit(10);
  }, [tenantId]);
  const [details, setDetails] = useState<{
    key: string;
    profiles?: { key: string; present: number; examples: string[] }[];
    keys: string[];
    rows: { group: string; value: number }[];
    truncated: boolean;
    error?: string;
  }>();
  const [bucketFocus, setBucketFocus] = useState<string | null>(null);
  useEffect(() => setBucketFocus(null), [tenantId, from, to, event, template]);
  const [priorTrend, setPriorTrend] = useState<{
    key: string;
    points: { label: string; value: number }[];
    matched: number;
    users: number;
    sessions: number;
  }>();
  const [trend, setTrend] = useState<{
    key: string;
    points: { label: string; value: number }[];
    truncated: boolean;
    error?: string;
  }>();
  const [state, setState] = useState<{
    key: string;
    current: ReportOption[];
    previous: ReportOption[];
    error?: string;
    warning?: string;
  }>();
  const key = JSON.stringify([tenantId, from, to, compare]);
  const catalogCache = useRef(
    new Map<string, { at: number; current: ReportOption[]; previous: ReportOption[] }>(),
  );
  const lastRevision = useRef(revision);
  useEffect(() => {
    catalogCache.current.clear();
  }, [tenantId]);
  useEffect(() => {
    if (scopeLoading || !to) return;
    let active = true;
    const force = lastRevision.current !== revision;
    lastRevision.current = revision;
    const cached = catalogCache.current.get(key);
    if (!force && cached && Date.now() - cached.at < 30000) {
      setState({ key, current: cached.current, previous: cached.previous });
      return;
    }
    const range = { from_ts: from, to_ts: to };
    Promise.all([
      api.eventOptions(tenantId, "", true, range),
      compare && from > 0
        ? api
            .eventOptions(tenantId, "", true, {
              from_ts: Math.max(0, from - (to - from) - 1),
              to_ts: from - 1,
            })
            .catch(() => null)
        : Promise.resolve([]),
    ])
      .then(([current, previous]) => {
        if (active) {
          if (previous === null) {
            setState({
              key,
              current,
              previous: [],
              warning: "Previous period unavailable. Current activity is still shown.",
            });
            return;
          }
          catalogCache.current.delete(key);
          catalogCache.current.set(key, { at: Date.now(), current, previous });
          while (catalogCache.current.size > 12) {
            const oldest = catalogCache.current.keys().next().value;
            if (oldest === undefined) break;
            catalogCache.current.delete(oldest);
          }
          setState({ key, current, previous });
        }
      })
      .catch((e) => {
        if (active)
          setState((old) =>
            old?.key === key && !old.error
              ? { ...old, warning: "Refresh failed. Showing last available event data." }
              : { key, current: [], previous: [], error: String(e.message ?? e) },
          );
      });
    return () => {
      active = false;
    };
  }, [key, tenantId, from, to, compare, revision, scopeLoading]);
  const ready = !scopeLoading && state?.key === key ? state : undefined;
  const [savedTenant, setSavedTenant] = useState("");
  const [saved, setSaved] = useState<{ id: string; name: string; query: string }[]>([]);
  const [saveError, setSaveError] = useState("");
  const [saving, setSaving] = useState(false);
  const [savedRevision, setSavedRevision] = useState(0);
  useEffect(() => {
    let active = true;
    setSaved([]);
    setSavedTenant("");
    setSaveError("");
    if (tenantId)
      api.analytics
        .views(tenantId)
        .then((v) => {
          if (active) {
            setSavedTenant(tenantId ?? "");
            setSaved(
              v.filter((x) => {
                try {
                  return ["guided-report-v1", "guided-mapping-v1"].includes(JSON.parse(x.query).kind);
                } catch {
                  return false;
                }
              }),
            );
          }
        })
        .catch(() => {
          if (active) setSaveError("Saved reports unavailable.");
        });
    return () => {
      active = false;
    };
  }, [tenantId, savedRevision]);
  const mappings = new Map<string, string[]>();
  for (const v of savedTenant === tenantId ? saved : []) {
    try {
      const m = JSON.parse(v.query);
      if (m.kind === "guided-mapping-v1" && Array.isArray(m.events) && typeof m.template === "string")
        mappings.set(
          m.template,
          m.events.filter((e: unknown) => typeof e === "string"),
        );
    } catch {}
  }
  const classify = (name: string, pattern: string, category: string) =>
    mappings.has(category)
      ? mappings.get(category)!.includes(name)
      : !pattern ||
        new RegExp(pattern, "i").test(
          name.replace(/([a-z0-9])([A-Z])/g, "$1 $2").replace(/[^a-zA-Z0-9]+/g, " "),
        );
  const pattern = reportTemplates.find((t) => t.name === template)?.pattern ?? "";
  const matches = (row: ReportOption) =>
    event ? row.value === event : classify(row.value, pattern, template);
  async function saveMapping() {
    if (
      !tenantId ||
      saving ||
      !mappingDraft.length ||
      mappings.has(mappingTemplate) ||
      savedTenant !== tenantId
    )
      return;
    setSaving(true);
    setSaveError("");
    try {
      await api.analytics.saveView(
        tenantId,
        "Event mapping: " + mappingTemplate,
        JSON.stringify({ kind: "guided-mapping-v1", template: mappingTemplate, events: mappingDraft }),
      );
      setSavedRevision((x) => x + 1);
      setMappingDraft([]);
    } catch {
      setSaveError("Could not save event mapping.");
    } finally {
      setSaving(false);
    }
  }
  const rows = (ready?.current ?? []).filter(matches).sort((a, b) => b.count - a.count);
  const catalogTotal = rows.reduce((n, r) => n + r.count, 0);
  const previous = (ready?.previous ?? []).filter(matches).reduce((n, r) => n + r.count, 0);

  const available = ready && !ready.error;
  const types = event
    ? [event]
    : mappings.has(template)
      ? Array.from(new Set(mappings.get(template)!)).sort()
      : pattern
        ? Array.from(
            new Set([...rows, ...(ready?.previous ?? []).filter(matches)].map((r) => r.value)),
          ).sort()
        : [];
  const typesKey = JSON.stringify(types);
  const validScope = Boolean(event || types.length || (!pattern && !mappings.has(template)));
  const focusStart = bucketFocus
    ? Date.parse(
        bucketFocus.length === 10 ? bucketFocus + "T00:00:00Z" : bucketFocus.replace(" ", "T") + ":00Z",
      )
    : NaN;
  const detailFrom = Number.isFinite(focusStart) ? Math.max(from, focusStart) : from;
  const detailTo = Number.isFinite(focusStart)
    ? Math.min(to, focusStart + (Number(hours) > 168 ? 86400000 : 3600000) - 1)
    : to;
  const detailKey = JSON.stringify([tenantId, detailFrom, detailTo, typesKey, dimension, revision]);
  const trendKey = JSON.stringify([tenantId, from, to, typesKey, revision, hours]);
  useEffect(() => {
    if (
      scopeLoading ||
      !tenantId ||
      !to ||
      !available ||
      !validScope ||
      !rows.length ||
      !showDimensions ||
      (!dimension && !discover)
    )
      return;
    const controller = new AbortController();
    const selectedTypes = JSON.parse(typesKey) as string[];
    if (selectedTypes.length > 100) {
      setDetails({
        key: detailKey,
        keys: [],
        rows: [],
        truncated: false,
        error: "Select one event to analyze this report.",
      });
      return;
    }
    const body = {
      tenant_id: tenantId,
      from_ts: detailFrom,
      to_ts: detailTo,
      types: selectedTypes,
      operation: "count",
      group: dimension,
      full_range: Boolean(dimension),
    };
    fetch("/api/proxy/query-explorer?mode=dimensions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: controller.signal,
      body: JSON.stringify(body),
    })
      .then(async (r) => {
        if (!r.ok) throw Error("Dimension report unavailable");
        return r.json();
      })
      .then((r) => {
        if (!controller.signal.aborted)
          setDetails({
            key: detailKey,
            keys: r.keys ?? [],
            profiles: r.profiles ?? [],
            rows: r.rows ?? [],
            truncated: r.truncated,
          });
      })
      .catch((e) => {
        if (!controller.signal.aborted)
          setDetails({ key: detailKey, keys: [], rows: [], truncated: false, error: String(e.message) });
      });
    return () => controller.abort();
  }, [
    detailKey,
    tenantId,
    detailFrom,
    detailTo,
    typesKey,
    dimension,
    discover,
    scopeLoading,
    available,
    rows.length,
    showDimensions,
    validScope,
    to,
  ]);
  const currentDetails = details?.key === detailKey ? details : undefined;
  const currentTrend = trend?.key === trendKey ? trend : undefined;
  const bucketSize = Number(hours) > 168 ? 86400000 : 3600000;
  const chartPoints = (() => {
    if (!currentTrend || currentTrend.truncated || currentTrend.error) return currentTrend?.points ?? [];
    const start = Math.floor(from / bucketSize) * bucketSize,
      end = Math.floor(to / bucketSize) * bucketSize;
    if (!Number.isFinite(start) || !Number.isFinite(end) || end < start || (end - start) / bucketSize >= 5000)
      return currentTrend.points;
    const values = new Map(currentTrend.points.map((p) => [p.label, p.value]));
    const points: { label: string; value: number }[] = [];
    for (let t = start; t <= end; t += bucketSize) {
      const iso = new Date(t).toISOString();
      const label = bucketSize === 86400000 ? iso.slice(0, 10) : iso.slice(0, 13).replace("T", " ") + ":00";
      points.push({ label, value: values.get(label) ?? 0 });
    }
    return points;
  })();
  const [knownKeys, setKnownKeys] = useState<{
    scope: string;
    profiles?: { key: string; present: number; examples: string[] }[];
    keys: string[];
  }>({ scope: "", keys: [] });
  const schemaScope = JSON.stringify([tenantId, detailFrom, detailTo, typesKey]);
  useEffect(() => {
    if (currentDetails && !dimension && !currentDetails.error)
      setKnownKeys({ scope: schemaScope, keys: currentDetails.keys, profiles: currentDetails.profiles });
  }, [currentDetails, dimension, schemaScope]);
  const keys = knownKeys.scope === schemaScope ? knownKeys.keys : [];
  const semanticPatterns: Record<string, RegExp> = {
    Technology: /device|browser|platform|operating.system|(^|[._])os($|[._])/i,
    Geography: /country|region|city|locale/i,
    Audience: /language|segment|plan|role|cohort/i,
    Website: /page|path|route|referrer|host/i,
    Engagement: /feature|action|screen|category|component/i,
    Acquisition: /source|medium|campaign|referr|channel|utm/i,
    Commerce: /currency|product|category|payment|sku/i,
    Search: /query|keyword|result|category/i,
    "Mobile app": /screen|version|device|platform|notification/i,
  };
  const preferred = semanticPatterns[template];
  const sensitiveProperty = (key: string) =>
    /(^|[^a-z])(email|password|token|secret|authorization|phone|address|uuid|ip|id)([^a-z]|$)|(?:user|session|request|device|order)id$/i.test(
      key.replace(/([a-z0-9])([A-Z])/g, "$1 $2"),
    );
  const profileMap = new Map(
    (knownKeys.scope === schemaScope ? (knownKeys.profiles ?? []) : []).map((p) => [p.key, p]),
  );
  const score = (k: string) => {
    const p = profileMap.get(k);
    return (preferred?.test(k) ? 1e9 : 0) + (p && p.examples.length > 1 ? p.present : 0);
  };
  const orderedKeys = [...keys].sort((a, b) => score(b) - score(a) || a.localeCompare(b));
  const recommendations = orderedKeys
    .filter((k) => !sensitiveProperty(k) && (profileMap.get(k)?.examples.length ?? 0) > 1)
    .slice(0, 4);
  const semanticHints = orderedKeys.filter((k) => !sensitiveProperty(k) && preferred?.test(k)).slice(0, 4);
  const [propertySearch, setPropertySearch] = useState("");
  useEffect(() => {
    setPropertySearch("");
  }, [schemaScope]);
  const visibleProperties = orderedKeys.filter((k) =>
    k.toLowerCase().includes(propertySearch.trim().toLowerCase()),
  );

  function moveWidget(w: string, delta: number) {
    setWidgets((old) => {
      const i = old.indexOf(w),
        j = i + delta;
      if (i < 0 || j < 0 || j >= old.length) return old;
      const next = [...old];
      [next[i], next[j]] = [next[j], next[i]];
      return next;
    });
  }
  const [reportName, setReportName] = useState("");
  const [businessEvent, setBusinessEvent] = useState("");
  const [businessLabel, setBusinessLabel] = useState("Conversions");
  useEffect(() => {
    setBusinessEvent("");
    setBusinessLabel("Conversions");
  }, [tenantId]);
  async function saveReport() {
    if (!tenantId || !reportName.trim() || saving) return;
    setSaving(true);
    setSaveError("");
    try {
      await api.analytics.saveView(
        tenantId,
        reportName.trim(),
        JSON.stringify({
          kind: "guided-report-v1",
          template,
          event,
          dimension,
          compare,
          widgets,
          businessEvent,
          businessLabel,
        }),
      );
      setReportName("");
      setSavedRevision((x) => x + 1);
    } catch {
      setSaveError("Could not save report.");
    } finally {
      setSaving(false);
    }
  }
  const openReport = useCallback((query: string) => {
    try {
      const v = JSON.parse(query);
      if (v.kind !== "guided-report-v1" || !reportTemplates.some((t) => t.name === v.template)) throw Error();
      setTemplate(v.template);
      setEvent(typeof v.event === "string" ? v.event : "");
      setDimension(typeof v.dimension === "string" ? v.dimension : "");
      setCompare(v.compare !== false);
      setBusinessEvent(typeof v.businessEvent === "string" ? v.businessEvent : "");
      setBusinessLabel(typeof v.businessLabel === "string" ? v.businessLabel : "Conversions");
      setWidgets(
        Array.isArray(v.widgets)
          ? Array.from(
              new Set<string>(
                v.widgets.filter(
                  (w: unknown) =>
                    typeof w === "string" &&
                    ["trend", "dimensions", "events", "insights", "journey"].includes(w),
                ),
              ),
            )
          : ["trend", "dimensions", "events", "insights", "journey"],
      );
      setBucketFocus(null);
      setDiscover(Boolean(v.dimension));
      setEventSearch("");
      setEventLimit(10);
    } catch {
      setSaveError("Invalid saved report.");
    }
  }, []);
  useEffect(() => {
    if (initialReport) openReport(initialReport);
  }, [initialReport, openReport]);
  async function renameReport(scope: string, id: string, name: string, query: string) {
    if (!tenantId || scope !== tenantId || savedTenant !== tenantId || saving) return;
    setSaving(true);
    setSaveError("");
    try {
      await api.analytics.updateView(scope, id, name, query);
      setSavedRevision((x) => x + 1);
    } catch {
      setSaveError(translate("Could not rename report.", language));
    } finally {
      setSaving(false);
    }
  }
  async function deleteReport(id: string) {
    if (!tenantId || savedTenant !== tenantId || saving) return;
    setSaving(true);
    try {
      await api.analytics.deleteView(tenantId, id);
      setSavedRevision((x) => x + 1);
    } catch {
      setSaveError("Could not delete report.");
    } finally {
      setSaving(false);
    }
  }
  const [journey, setJourney] = useState<{
    key: string;
    funnel: { event_name: string; sessions: number; conversion_rate: number }[];
    retention: { cohort_period: string; cohort_size: number; retained_pct: number[] }[];
    errors: string[];
  }>();
  const journeyKey = JSON.stringify([tenantId, from, to, revision]);
  const showJourney = widgets.includes("journey");
  useEffect(() => {
    if (scopeLoading || !tenantId || !to || !showJourney) return;
    let active = true;
    const range = { from_ts: from, to_ts: to };
    Promise.allSettled([
      api.analytics.suggestedFunnel(tenantId, from, to).then((steps) =>
        steps.length > 1
          ? api.analytics.funnel(
              tenantId,
              steps.slice(0, 5).map((x) => x.event_name),
              from,
              to,
            )
          : [],
      ),
      api.analytics.retention(tenantId, "daily", range),
    ]).then(([f, r]) => {
      if (active)
        setJourney({
          key: journeyKey,
          funnel: f.status === "fulfilled" ? f.value : [],
          retention: r.status === "fulfilled" ? r.value : [],
          errors: [
            ...(f.status === "rejected" ? ["Funnel unavailable"] : []),
            ...(r.status === "rejected" ? ["Retention unavailable"] : []),
          ],
        });
    });
    return () => {
      active = false;
    };
  }, [journeyKey, tenantId, from, to, scopeLoading, showJourney]);
  const currentJourney = journey?.key === journeyKey ? journey : undefined;
  const summaryRevision = useRef(revision);
  const [summary, setSummary] = useState<{
    key: string;
    users: number;
    sessions: number;
    matched: number;
    identified_events: number;
    error?: string;
  }>();
  const summaryKey = JSON.stringify([tenantId, from, to, typesKey, revision]);
  const needsTrend = widgets.includes("trend") || widgets.includes("insights");
  useEffect(() => {
    if (scopeLoading || !tenantId || !to || !available || !validScope) return;
    const controller = new AbortController();
    const selectedTypes = JSON.parse(typesKey) as string[];
    const forceRefresh = summaryRevision.current !== revision;
    summaryRevision.current = revision;
    if (selectedTypes.length > 100) {
      setSummary({
        key: summaryKey,
        users: 0,
        sessions: 0,
        matched: 0,
        identified_events: 0,
        error: "Select one event for identity metrics.",
      });
      setTrend({ key: trendKey, points: [], truncated: false, error: "Select one event to view the trend." });
      return;
    }
    fetch("/api/proxy/query-explorer?mode=dimensions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: controller.signal,
      body: JSON.stringify({
        tenant_id: tenantId,
        from_ts: from,
        to_ts: to,
        types: selectedTypes,
        operation: "count",
        summary: true,
        cache_summary: !forceRefresh,
        include_trend: needsTrend,
        time_bucket: needsTrend ? (Number(hours) > 168 ? "day" : "hour") : "",
      }),
    })
      .then(async (r) => {
        if (!r.ok) throw Error("Identity metrics unavailable");
        return r.json();
      })
      .then((r) => {
        if (!controller.signal.aborted) {
          setSummary({
            key: summaryKey,
            users: r.users,
            sessions: r.sessions,
            matched: r.matched,
            identified_events: r.identified_events,
          });
          setTrend(
            needsTrend
              ? {
                  key: trendKey,
                  points: (r.rows ?? []).map((x: { group: string; value: number }) => ({
                    label: x.group,
                    value: x.value,
                  })),
                  truncated: r.truncated,
                }
              : undefined,
          );
        }
      })
      .catch((e) => {
        if (!controller.signal.aborted) {
          setSummary({
            key: summaryKey,
            users: 0,
            sessions: 0,
            matched: 0,
            identified_events: 0,
            error: String(e.message),
          });
          setTrend({ key: trendKey, points: [], truncated: false, error: String(e.message) });
        }
      });
    return () => controller.abort();
  }, [
    summaryKey,
    trendKey,
    tenantId,
    from,
    to,
    typesKey,
    hours,
    scopeLoading,
    available,
    validScope,
    needsTrend,
    revision,
  ]);
  const priorKey = JSON.stringify([tenantId, from, to, typesKey, revision, hours]);
  const showTrend = widgets.includes("trend");
  useEffect(() => {
    if (!compare || scopeLoading || !tenantId || !available || !validScope || from <= 0) return;
    const selectedTypes = JSON.parse(typesKey) as string[];
    if (selectedTypes.length > 100) return;
    const controller = new AbortController(),
      start = Math.max(0, from - (to - from) - 1),
      end = from - 1;
    const size = Number(hours) > 168 ? 86400000 : 3600000;
    fetch("/api/proxy/query-explorer?mode=dimensions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: controller.signal,
      body: JSON.stringify({
        tenant_id: tenantId,
        from_ts: start,
        to_ts: end,
        types: selectedTypes,
        operation: "count",
        summary: true,
        cache_summary: true,
        include_trend: showTrend,
        time_bucket: showTrend ? (size === 86400000 ? "day" : "hour") : "",
      }),
    })
      .then(async (r) => {
        if (!r.ok) throw Error();
        return r.json();
      })
      .then((r) => {
        if (controller.signal.aborted) return;
        const values = new Map<string, number>(
          (r.rows ?? []).map((x: { group: string; value: number }) => [x.group, x.value]),
        );
        const points: { label: string; value: number }[] = [];
        for (
          let t = Math.floor(start / size) * size;
          showTrend && !r.truncated && t <= end && points.length < 5000;
          t += size
        ) {
          const iso = new Date(t).toISOString(),
            label = size === 86400000 ? iso.slice(0, 10) : iso.slice(0, 13).replace("T", " ") + ":00";
          points.push({ label, value: values.get(label) ?? 0 });
        }
        setPriorTrend({
          key: priorKey,
          points: showTrend && !r.truncated ? points : [],
          matched: r.matched,
          users: r.users,
          sessions: r.sessions,
        });
      })
      .catch(() => {
        if (!controller.signal.aborted) setPriorTrend(undefined);
      });
    return () => controller.abort();
  }, [
    priorKey,
    compare,
    scopeLoading,
    tenantId,
    available,
    validScope,
    from,
    to,
    typesKey,
    hours,
    showTrend,
  ]);
  const comparisonPoints =
    compare &&
    showTrend &&
    !!currentTrend &&
    (to - from + 1) % bucketSize === 0 &&
    !currentTrend?.truncated &&
    !currentTrend?.error &&
    priorTrend?.key === priorKey &&
    priorTrend.points.length === chartPoints.length
      ? priorTrend.points
      : undefined;
  const identity = summary?.key === summaryKey && !summary.error ? summary : undefined;
  const total = identity?.matched ?? catalogTotal;
  const priorIdentity = compare && priorTrend?.key === priorKey ? priorTrend : undefined;
  const exactComparison = identity !== undefined && priorIdentity !== undefined;
  const baseline = exactComparison ? priorIdentity.matched : previous;
  const catalogIncomplete = identity !== undefined && identity.matched !== catalogTotal;
  const comparable =
    compare && from > 0 && (exactComparison || (!ready?.warning && !!available && !catalogIncomplete));
  const change =
    comparable && baseline > 0
      ? (((exactComparison ? identity.matched : catalogTotal) - baseline) / baseline) * 100
      : null;
  const newActivity = comparable && baseline === 0 && (exactComparison ? identity.matched : catalogTotal) > 0;
  const [realtime, setRealtime] = useState<{
    tenant: string;
    users: number;
    sessions: number;
    matched: number;
    error?: string;
  }>();
  const [showRealtime, setShowRealtime] = useState(false);
  useEffect(() => {
    if (!showRealtime || scopeLoading || !tenantId) return;
    let active = true;
    let busy = false;
    const controller = new AbortController();
    setRealtime(undefined);
    async function load() {
      if (busy || document.visibilityState !== "visible") return;
      busy = true;
      try {
        const now = Date.now();
        const response = await fetch("/api/proxy/query-explorer?mode=dimensions", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          signal: controller.signal,
          body: JSON.stringify({
            tenant_id: tenantId,
            from_ts: now - 300000,
            to_ts: now,
            operation: "count",
            summary: true,
          }),
        });
        if (!response.ok) throw Error();
        const r = await response.json();
        if (active)
          setRealtime({ tenant: tenantId, users: r.users, sessions: r.sessions, matched: r.matched });
      } catch {
        if (active)
          setRealtime({
            tenant: tenantId,
            users: 0,
            sessions: 0,
            matched: 0,
            error: "Realtime report unavailable",
          });
      } finally {
        busy = false;
      }
    }
    void load();
    const timer = window.setInterval(load, 15000);
    return () => {
      active = false;
      controller.abort();
      window.clearInterval(timer);
    };
  }, [showRealtime, scopeLoading, tenantId]);

  const currentByEvent = new Map(rows.map((r) => [r.value, r.count]));
  const priorByEvent = new Map((ready?.previous ?? []).filter(matches).map((r) => [r.value, r.count]));
  const movers =
    compare && from > 0 && !ready?.warning
      ? Array.from(new Set([...rows.map((r) => r.value), ...priorByEvent.keys()]))
          .map((name) => {
            const now = currentByEvent.get(name) ?? 0;
            const before = priorByEvent.get(name) ?? 0;
            return { name, now, before, delta: now - before };
          })
          .filter((x) => Math.max(x.now, x.before) >= 20 && Math.abs(x.delta) >= 10)
          .sort((a, b) => Math.abs(b.delta) - Math.abs(a.delta))
          .slice(0, 3)
      : [];
  const anomaly = (() => {
    if (
      !needsTrend ||
      !currentTrend ||
      currentTrend.truncated ||
      currentTrend.error ||
      chartPoints.length < 9
    )
      return null;
    const stamp = (label: string) =>
      Date.parse(label.length === 10 ? label + "T00:00:00Z" : label.replace(" ", "T") + ":00Z");
    const complete = chartPoints.filter((x) => {
      const t = stamp(x.label);
      return Number.isFinite(t) && t >= from && t + bucketSize <= to + 1;
    });
    if (complete.length < 8) return null;
    const last = complete[complete.length - 1],
      prior = complete.slice(0, -1),
      lastTime = stamp(last.label);
    const period = bucketSize === 86400000 ? 7 * 86400000 : 86400000;
    const seasonal = prior.filter((x) => (lastTime - stamp(x.label)) % period === 0).slice(-28);
    const useSeasonal = seasonal.length >= 7;
    const baseline = useSeasonal ? seasonal : prior.slice(-28);
    const mean = baseline.reduce((n, x) => n + x.value, 0) / baseline.length;
    const sd = Math.sqrt(
      baseline.reduce((n, x) => n + (x.value - mean) ** 2, 0) / Math.max(1, baseline.length - 1),
    );
    const z = (last.value - mean) / Math.max(sd, Math.sqrt(mean), 1);
    return mean >= 10 && Math.abs(z) >= 3
      ? {
          last,
          mean,
          z,
          baselineCount: baseline.length,
          method: useSeasonal
            ? bucketSize === 86400000
              ? "same weekday (UTC)"
              : "same hour of day (UTC)"
            : "recent complete buckets",
        }
      : null;
  })();
  const rankingSource =
    compare && !ready?.warning && (eventSort === "growth" || eventSort === "decline")
      ? [
          ...rows,
          ...(ready?.previous ?? [])
            .filter(matches)
            .filter((r) => !currentByEvent.has(r.value))
            .map((r) => ({ ...r, count: 0 })),
        ]
      : rows;
  const rankedEvents = rankingSource
    .filter((r) => r.value.toLowerCase().includes(eventSearch.toLowerCase()))
    .sort((a, b) =>
      eventSort === "name"
        ? a.value.localeCompare(b.value)
        : compare && !ready?.warning && eventSort === "growth"
          ? b.count - (priorByEvent.get(b.value) ?? 0) - (a.count - (priorByEvent.get(a.value) ?? 0))
          : compare && !ready?.warning && eventSort === "decline"
            ? a.count - (priorByEvent.get(a.value) ?? 0) - (b.count - (priorByEvent.get(b.value) ?? 0))
            : b.count - a.count,
    );
  const trackingDiagnostics: { title: string; detail: string; action?: string }[] = [];
  if (identity && identity.matched > 0) {
    if (identity.identified_events === 0)
      trackingDiagnostics.push({
        title: "No identified activity",
        detail: "None of the recorded events has a user ID. Verify identification in the SDK.",
      });
    if (identity.sessions === 0)
      trackingDiagnostics.push({
        title: "No session IDs",
        detail: "Session-based reports cannot represent this activity reliably. Verify session tracking.",
      });
    if (catalogIncomplete)
      trackingDiagnostics.push({
        title: "Catalog discrepancy",
        detail:
          "Event catalog totals differ from database totals. Rankings may not cover every recorded action.",
      });
  }
  if (exactComparison && priorIdentity.matched >= 20 && identity.matched === 0)
    trackingDiagnostics.push({
      title: "Activity stopped",
      detail:
        "The previous period contained " +
        priorIdentity.matched.toLocaleString() +
        " events, but the current period contains none. Check ingestion and deployment changes.",
    });
  const vanished = movers.filter((m) => m.now === 0 && m.before >= 20);
  for (const m of vanished)
    trackingDiagnostics.push({
      title: "Event no longer recorded",
      detail:
        m.name + " had " + m.before.toLocaleString() + " occurrences in the previous period and none now.",
      action: m.name,
    });
  const focusedPoint = bucketFocus ? chartPoints.find((p) => p.label === bucketFocus) : undefined;
  const businessCount = ready?.current.find((r) => r.value === businessEvent)?.count ?? 0;
  function exportReport() {
    const cell = (v: unknown) =>
      typeof v === "number"
        ? String(v)
        : '"' +
          String(v ?? "")
            .replace(/^[\s]*[=+@-]/, "'$&")
            .replace(/"/g, '""') +
          '"';
    const records: unknown[][] = [
      ["Section", "Metric or label", "Current", "Previous", "Notes"],
      ["Report", "Template", template, "", ""],
      ["Report", "From UTC", new Date(from).toISOString(), "", ""],
      ["Report", "To UTC", new Date(to).toISOString(), "", ""],
      [
        "KPI",
        "Total events",
        total,
        priorIdentity?.matched ?? (compare && !ready?.warning ? previous : ""),
        identity ? "Database count" : "Catalog count",
      ],
      ["KPI", "Identified users", identity?.users, priorIdentity?.users, "Distinct non-empty IDs"],
      ["KPI", "Sessions", identity?.sessions, priorIdentity?.sessions, "Distinct non-empty IDs"],
      [
        "KPI",
        "Change (%)",
        change,
        "",
        !comparable
          ? "Comparison unavailable"
          : newActivity
            ? "New activity; zero baseline"
            : exactComparison
              ? "Database comparison"
              : "Catalog estimate",
      ],
      ...rows.map((r) => [
        "Events",
        r.value,
        r.count,
        compare && !ready?.warning ? (priorByEvent.get(r.value) ?? 0) : "",
        "Catalog count",
      ]),
      ...chartPoints.map((p, i) => [
        "Trend",
        p.label,
        p.value,
        comparisonPoints?.[i]?.value ?? "",
        currentTrend?.truncated ? "Partial results" : "UTC",
      ]),
      ...(dimension && currentDetails && !currentDetails.error
        ? currentDetails.rows.map((r) => [
            "Breakdown",
            r.group,
            r.value,
            "",
            dimension + (currentDetails.truncated ? " (partial)" : ""),
          ])
        : []),
    ];
    const csv = records.map((row) => row.map(cell).join(",")).join("\r\n");
    const url = URL.createObjectURL(new Blob(["\uFEFF", csv], { type: "text/csv;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "analytics-" + template.toLowerCase().replace(/[^a-z0-9]+/g, "-") + ".csv";
    a.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  return (
    <div className="grid min-w-0 gap-5">
      {confirmation}
      <div className="min-w-0 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <PageHeader
              title={<>{template}</>}
              description={
                <>
                  {reportTemplates.find((t) => t.name === template)?.description} · {formatTimeRange(hours)}
                </>
              }
            />
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => setSettingsOpen(true)}>
              {translate("Report settings", language)}
            </Button>
            <button
              className="rounded border border-border px-3 py-2 text-sm"
              onClick={() => setRevision((x) => x + 1)}
            >
              Refresh
            </button>
            <details className="eye-action-menu">
              <summary>{translate("More", language)}</summary>
              <div>
                <button
                  disabled={!available}
                  onClick={(e) => {
                    exportReport();
                    e.currentTarget.closest("details")?.removeAttribute("open");
                  }}
                >
                  {translate("Export CSV", language)}
                </button>
                <button
                  onClick={(e) => {
                    e.currentTarget.closest("details")?.removeAttribute("open");
                    window.print();
                  }}
                >
                  {translate("Print / PDF", language)}
                </button>
                {onAdvanced && (
                  <button
                    onClick={(e) => {
                      e.currentTarget.closest("details")?.removeAttribute("open");
                      onAdvanced();
                    }}
                  >
                    {translate("Advanced explorer", language)}
                  </button>
                )}
              </div>
            </details>
          </div>
        </div>
        {settingsOpen && (
          <Dialog title={translate("Report settings", language)} onClose={() => setSettingsOpen(false)}>
            <Tabs
              label={translate("Report settings", language)}
              panelId="report-settings-panel"
              value={settingsTab}
              onChange={setSettingsTab}
              items={[
                { value: "layout", label: translate("Layout", language) },
                { value: "saved", label: translate("Saved reports", language) },
                { value: "mapping", label: translate("Event mappings", language) },
                { value: "business", label: translate("Business metric", language) },
              ]}
            />
            <div
              role="tabpanel"
              id="report-settings-panel"
              aria-labelledby={`report-settings-panel-tab-${["layout", "saved", "mapping", "business"].indexOf(settingsTab)}`}
              className="pt-3"
            >
              {settingsTab === "layout" && (
                <div>
                  <div className="mt-3 flex flex-wrap gap-3">
                    {["trend", "dimensions", "events", "insights", "journey"].map((w) => (
                      <label key={w} className="flex items-center gap-1 text-sm capitalize">
                        <ControlInput
                          type="checkbox"
                          checked={widgets.includes(w)}
                          onChange={(e) =>
                            setWidgets((old) => (e.target.checked ? [...old, w] : old.filter((x) => x !== w)))
                          }
                        />
                        {w}
                      </label>
                    ))}
                    <label className="flex items-center gap-1 text-sm">
                      <ControlInput
                        type="checkbox"
                        checked={live}
                        onChange={(e) => setLive(e.target.checked)}
                      />{" "}
                      Refresh every 30 seconds
                    </label>
                  </div>
                  <div className="mt-3 flex flex-wrap gap-2">
                    {widgets.map((w, i) => (
                      <div
                        key={w}
                        className="flex items-center gap-2 rounded border border-border px-2 py-1 text-xs capitalize"
                      >
                        {w}
                        <button
                          aria-label={"Move " + w + " earlier"}
                          disabled={i === 0}
                          onClick={() => moveWidget(w, -1)}
                          className="disabled:opacity-30"
                        >
                          ↑
                        </button>
                        <button
                          aria-label={"Move " + w + " later"}
                          disabled={i === widgets.length - 1}
                          onClick={() => moveWidget(w, 1)}
                          className="disabled:opacity-30"
                        >
                          ↓
                        </button>
                      </div>
                    ))}
                  </div>
                </div>
              )}
              {settingsTab === "saved" && (
                <div>
                  <div className="mt-3 flex flex-wrap gap-2">
                    <ControlInput
                      aria-label="Report name"
                      placeholder="Name this report"
                      value={reportName}
                      maxLength={100}
                      onChange={(e) => setReportName(e.target.value)}
                      className="rounded border border-border bg-surface-2 px-3 py-2 text-sm"
                    />
                    <Button
                      variant="primary"
                      disabled={!tenantId || !reportName.trim() || saving}
                      onClick={() => void saveReport()}
                      className="rounded bg-accent px-3 py-2 text-sm text-accent-fg disabled:opacity-50"
                    >
                      Save report
                    </Button>
                  </div>
                  {saveError && <Notice tone="danger">{saveError}</Notice>}
                  <div className="mt-2 space-y-2">
                    {(savedTenant === tenantId ? saved : [])
                      .filter((v) => {
                        try {
                          return JSON.parse(v.query).kind === "guided-report-v1";
                        } catch {
                          return false;
                        }
                      })
                      .map((v) => (
                        <div key={v.id} className="flex justify-between gap-2 text-sm">
                          <button onClick={() => openReport(v.query)} className="text-accent">
                            {v.name}
                          </button>
                          <div className="flex flex-wrap gap-2">
                            <SavedReportShare
                              key={`${savedTenant}:${v.id}`}
                              tenantId={savedTenant}
                              reportId={v.id}
                              disabled={saving}
                            />
                            <SavedReportRename
                              tenantId={savedTenant}
                              report={v}
                              disabled={saving}
                              onRename={renameReport}
                            />
                            <button
                              disabled={saving}
                              onClick={async () => {
                                if (await confirm({ title: "Delete this saved report?", description: v.name, confirmLabel: "Delete", danger: true })) void deleteReport(v.id);
                              }}
                              className="text-danger"
                            >
                              Delete
                            </button>
                          </div>
                        </div>
                      ))}
                  </div>
                </div>
              )}
              {settingsTab === "mapping" && (
                <div>
                  <div className="mt-3 space-y-2">
                    <ControlSelect
                      aria-label="Report category"
                      value={mappingTemplate}
                      onChange={(e) => {
                        setMappingTemplate(e.target.value);
                        setMappingDraft(mappings.get(e.target.value) ?? []);
                      }}
                      className="rounded border border-border bg-surface-2 p-2 text-sm"
                    >
                      {reportTemplates
                        .filter((t) => t.pattern)
                        .map((t) => (
                          <option key={t.name}>{t.name}</option>
                        ))}
                    </ControlSelect>
                    <p className="text-xs text-fg-muted">
                      Choose exact events to override automatic classification for this category.
                    </p>
                    <ControlInput
                      aria-label="Search events for mapping"
                      placeholder="Find an event…"
                      value={mappingSearch}
                      onChange={(e) => setMappingSearch(e.target.value)}
                      className="w-full rounded border border-border bg-surface-2 p-2 text-sm"
                    />
                    <p className="text-xs text-fg-muted">{mappingDraft.length} selected</p>
                    <div className="max-h-48 overflow-auto">
                      {Array.from(new Set([...(ready?.current ?? []).map((r) => r.value), ...mappingDraft]))
                        .filter((name) => name.toLowerCase().includes(mappingSearch.toLowerCase()))
                        .map((name) => (
                          <label key={name} className="flex gap-2 py-1 text-xs">
                            <ControlInput
                              type="checkbox"
                              checked={mappingDraft.includes(name)}
                              onChange={(e) =>
                                setMappingDraft((old) =>
                                  e.target.checked ? [...old, name] : old.filter((x) => x !== name),
                                )
                              }
                            />
                            {name}
                          </label>
                        ))}
                    </div>
                    <button
                      disabled={
                        saving ||
                        !mappingDraft.length ||
                        mappings.has(mappingTemplate) ||
                        savedTenant !== tenantId
                      }
                      onClick={() => void saveMapping()}
                      className="rounded border border-border px-3 py-2 text-xs disabled:opacity-40"
                    >
                      Save mapping
                    </button>
                    {(savedTenant === tenantId ? saved : [])
                      .filter((v) => {
                        try {
                          return JSON.parse(v.query).kind === "guided-mapping-v1";
                        } catch {
                          return false;
                        }
                      })
                      .map((v) => (
                        <div key={v.id} className="flex justify-between text-xs">
                          <span>{v.name}</span>
                          <button
                            disabled={saving}
                            onClick={() => void deleteReport(v.id)}
                            className="text-danger"
                          >
                            Remove override
                          </button>
                        </div>
                      ))}
                  </div>
                </div>
              )}
              {settingsTab === "business" && (
                <div>
                  <div className="flex flex-wrap items-end gap-3 p-4">
                    <label className="text-xs text-fg-muted">
                      Metric name
                      <ControlInput
                        maxLength={80}
                        value={businessLabel}
                        onChange={(e) => setBusinessLabel(e.target.value)}
                        className="mt-1 block rounded border border-border bg-surface-2 p-2 text-sm"
                      />
                    </label>
                    <label className="text-xs text-fg-muted">
                      Count this event
                      <ControlSelect
                        searchable
                        value={businessEvent}
                        onChange={(e) => setBusinessEvent(e.target.value)}
                        className="mt-1 block rounded border border-border bg-surface-2 p-2 text-sm"
                      >
                        <option value="">Choose an event</option>
                        {businessEvent && !ready?.current.some((r) => r.value === businessEvent) && (
                          <option value={businessEvent}>{businessEvent}</option>
                        )}
                        {(ready?.current ?? []).map((r) => (
                          <option key={r.value} value={r.value}>
                            {r.value}
                          </option>
                        ))}
                      </ControlSelect>
                    </label>
                    {businessEvent && (
                      <div>
                        <p className="text-xs text-fg-muted">{businessLabel || "Business metric"}</p>
                        <p className="text-2xl font-semibold">
                          {available ? businessCount.toLocaleString() : "—"}
                        </p>
                      </div>
                    )}
                    <p className="basis-full text-xs text-fg-muted">
                      Counts occurrences of your chosen business event across the tenant and global time
                      range; not revenue or a unique-user conversion rate.
                    </p>
                  </div>
                </div>
              )}
            </div>
          </Dialog>
        )}

        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-sm">
            {translate("Report", language)}
            <ControlSelect
              searchable
              value={template}
              onChange={(e) => {
                setTemplate(e.target.value);
                setEvent("");
                setDimension("");
                setDiscover(false);
              }}
            >
              {reportTemplates.map((item) => (
                <option key={item.name} value={item.name}>
                  {translate(item.name, language)}
                </option>
              ))}
            </ControlSelect>
          </label>
          <label className="text-sm">
            Event{" "}
            <ControlSelect
              searchable
              className="ml-2 rounded border border-border bg-surface-2 p-2"
              value={event}
              onChange={(e) => {
                setEvent(e.target.value);
                setDimension("");
              }}
            >
              <option value="">All matching events</option>
              {event && !ready?.current.some((r) => r.value === event) && (
                <option value={event}>{event}</option>
              )}
              {(ready?.current ?? [])
                .filter((r) => classify(r.value, pattern, template))
                .map((r) => (
                  <option key={r.value} value={r.value}>
                    {r.value}
                  </option>
                ))}
            </ControlSelect>
          </label>
          <label className="flex items-center gap-2 text-sm">
            <ControlInput type="checkbox" checked={compare} onChange={(e) => setCompare(e.target.checked)} />{" "}
            Compare previous period
          </label>
        </div>
        {!ready && (
          <p role="status" className="text-sm text-fg-muted">
            Loading report…
          </p>
        )}
        {ready?.warning && (
          <p role="status" className="text-xs text-fg-muted">
            {ready.warning}
          </p>
        )}
        {ready?.error && <Notice tone="danger">{ready.error}</Notice>}
        <div className="grid gap-2 sm:grid-cols-3">
          {[
            {
              label: "Total events",
              value: total.toLocaleString(),
              help: "Recorded actions in this report",
              spark:
                currentTrend && !currentTrend.truncated && !currentTrend.error
                  ? chartPoints.map((p) => p.value)
                  : undefined,
            },
            {
              label: "Event types",
              value: String(rows.length),
              help: "Different tracked actions",
              spark: undefined,
            },
            {
              label: "Change",
              value: !compare
                ? "—"
                : newActivity
                  ? "New activity"
                  : change !== null
                    ? (change >= 0 ? "+" : "") + change.toFixed(1) + "%"
                    : comparable
                      ? "No activity"
                      : "—",
              help: !compare
                ? "Comparison disabled"
                : !comparable
                  ? "Previous period unavailable"
                  : exactComparison
                    ? "Database count · preceding equal period"
                    : "Catalog estimate · preceding equal period",
              spark: comparisonPoints?.map((p, i) => chartPoints[i].value - p.value),
            },
          ].map((m) => (
            <Card key={m.label}>
              <div className="p-3">
                <p className="text-xs font-medium text-fg-muted">{m.label}</p>
                <div className="flex items-center justify-between gap-2">
                  <p className="mt-1 text-2xl font-semibold tabular-nums">{available ? m.value : "—"}</p>
                  {available && m.spark && <MetricSparkline values={m.spark} />}
                </div>
                <p className="text-xs text-fg-muted">{m.help}</p>
              </div>
            </Card>
          ))}
        </div>
        <details className="eye-page-guide">
          <summary>{translate("Identity details", language)}</summary>
          <div className="grid gap-3 sm:grid-cols-3">
            {[
              {
                label: "Identified active users",
                value: identity?.users,
                help: "Distinct non-empty user IDs",
                before: priorIdentity?.users,
              },
              {
                label: "Active sessions",
                value: identity?.sessions,
                help: "Distinct non-empty session IDs",
                before: priorIdentity?.sessions,
              },
              {
                label: "Identity coverage",
                value:
                  identity && identity.matched
                    ? Math.round((identity.identified_events / identity.matched) * 100) + "%"
                    : undefined,
                help: "Events with a recorded user ID",
                before: undefined,
              },
            ].map((m) => (
              <Card key={m.label}>
                <div className="p-4">
                  <p className="text-xs text-fg-muted">{m.label}</p>
                  <p className="mt-1 text-2xl font-semibold">{m.value?.toLocaleString() ?? "—"}</p>
                  <p className="text-xs text-fg-muted">{m.help}</p>
                  {typeof m.value === "number" && m.before !== undefined && (
                    <p className="mt-1 text-xs tabular-nums text-fg-muted">
                      {m.before > 0
                        ? `${m.value >= m.before ? "+" : ""}${(((m.value - m.before) / m.before) * 100).toFixed(1)}% vs previous`
                        : m.value > 0
                          ? "New activity vs previous"
                          : "No change"}
                    </p>
                  )}
                </div>
              </Card>
            ))}
          </div>
        </details>
        {catalogIncomplete && (
          <p role="status" className="text-xs text-fg-muted">
            Event catalog and database totals differ. Total events uses the database count; event rankings use
            the catalog.
          </p>
        )}
        {summary?.key === summaryKey && summary.error && (
          <p className="text-xs text-danger">{summary.error}</p>
        )}
        <details className="eye-page-guide">
          <summary>{translate("Realtime · last 5 minutes", language)}</summary>
          <Section
            title="Realtime · last 5 minutes"
            action={
              <button className="text-sm text-accent" onClick={() => setShowRealtime((x) => !x)}>
                {showRealtime ? "Stop" : "Start live report"}
              </button>
            }
          >
            {showRealtime && (
              <div className="grid gap-3 p-4 sm:grid-cols-3">
                {realtime?.tenant === tenantId && realtime.error ? (
                  <Notice tone="danger">{realtime.error}</Notice>
                ) : (
                  [
                    { label: "Identified users", value: realtime?.users },
                    { label: "Sessions", value: realtime?.sessions },
                    { label: "Events", value: realtime?.matched },
                  ].map((m) => (
                    <div key={m.label}>
                      <p className="text-xs text-fg-muted">{m.label}</p>
                      <p className="text-xl font-semibold">
                        {realtime?.tenant === tenantId ? (m.value?.toLocaleString() ?? "—") : "—"}
                      </p>
                    </div>
                  ))
                )}
                <p className="text-xs text-fg-muted sm:col-span-3">
                  Entire selected tenant, independent of global time and event filters. Refreshes every 15
                  seconds.
                </p>
              </div>
            )}
          </Section>
        </details>
        {available && !rows.length && (
          <p className="rounded border border-border p-4 text-sm text-fg-muted">
            No matching events. Try Overview or change the global time range. Templates match event names
            automatically.
          </p>
        )}
        <div className="grid gap-4 lg:grid-cols-2">
          {widgets.map((w) => (
            <section
              key={w}
              className={"min-w-0 " + (["trend", "journey"].includes(w) ? "lg:col-span-2" : "")}
            >
              {w === "trend" && available && validScope && widgets.includes("trend") && (
                <Section title="Activity over time">
                  <div className="p-4">
                    {currentTrend?.error ? (
                      <p className="text-sm text-danger">{currentTrend.error}</p>
                    ) : chartPoints.length ? (
                      <WorkspaceTrend
                        points={chartPoints}
                        previous={comparisonPoints}
                        onSelect={(label) => {
                          setBucketFocus(label);
                          setDiscover(true);
                        }}
                      />
                    ) : (
                      <p className="text-sm text-fg-muted">
                        {currentTrend ? "No activity available." : "Loading activity…"}
                      </p>
                    )}
                    {focusedPoint && (
                      <div className="mt-3 flex items-center justify-between gap-2 rounded-lg border border-border p-3 text-sm">
                        <span>
                          {focusedPoint.label} UTC ·{" "}
                          <strong>{focusedPoint.value.toLocaleString()} events</strong>
                        </span>
                        <button onClick={() => setBucketFocus(null)} className="text-xs text-accent">
                          Clear selection
                        </button>
                      </div>
                    )}
                    {currentTrend?.truncated && (
                      <p className="text-xs text-fg-muted">Partial results — analysis limits reached.</p>
                    )}
                  </div>
                </Section>
              )}
              {w === "dimensions" && available && widgets.includes("dimensions") && (
                <Section title={bucketFocus ? "Breakdown · " + bucketFocus + " UTC" : "Break down activity"}>
                  <div className="space-y-3 p-4">
                    {rows.length === 0 && (
                      <p className="text-xs text-fg-muted">
                        No current activity in this scope. Change the time range or event selection to
                        discover properties.
                      </p>
                    )}
                    <label className="text-sm">
                      <button
                        disabled={rows.length === 0}
                        onClick={() => setDiscover(true)}
                        className="mr-2 rounded border border-border px-2 py-1 text-xs text-accent"
                      >
                        Discover properties
                      </button>
                      Group by{" "}
                      <ControlSelect
                        searchable
                        aria-label="Group by property"
                        disabled={rows.length === 0}
                        value={dimension}
                        onChange={(e) => setDimension(e.target.value)}
                        className="ml-2 rounded border border-border bg-surface-2 p-2"
                      >
                        <option value="">Choose a property</option>
                        {dimension && !visibleProperties.includes(dimension) && (
                          <option value={dimension}>{dimension}</option>
                        )}
                        {visibleProperties.map((k) => (
                          <option key={k} value={k}>
                            {k}
                            {sensitiveProperty(k) ? " · identifier" : ""}
                          </option>
                        ))}
                      </ControlSelect>
                    </label>
                    {keys.length > 8 && (
                      <ControlInput
                        aria-label="Filter properties"
                        placeholder="Find a property…"
                        value={propertySearch}
                        onChange={(e) => setPropertySearch(e.target.value)}
                        className="w-full rounded border border-border bg-surface-2 px-2 py-1.5 text-xs"
                      />
                    )}
                    {dimension && sensitiveProperty(dimension) && (
                      <p className="text-xs text-fg-muted">
                        This property may contain identifiers or sensitive values. Review before exporting or
                        sharing.
                      </p>
                    )}
                    {!dimension && semanticHints.length > 0 && (
                      <p className="text-xs text-fg-muted">
                        Relevant properties for {template}: {semanticHints.join(", ")}
                      </p>
                    )}
                    {!dimension && recommendations.length > 0 && (
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-xs text-fg-muted">Recommended breakdowns</span>
                        {recommendations.map((k) => (
                          <button
                            key={k}
                            title={
                              (profileMap.get(k)?.present ?? 0).toLocaleString() +
                              " scanned events contain this property"
                            }
                            onClick={() => setDimension(k)}
                            className="rounded-full border border-border px-3 py-1 text-xs hover:border-accent hover:text-accent"
                          >
                            {k}
                          </button>
                        ))}
                      </div>
                    )}
                    {currentDetails?.error ? (
                      <p className="text-sm text-danger">{currentDetails.error}</p>
                    ) : dimension && currentDetails ? (
                      <>
                        <BarBreakdown
                          data={[...currentDetails.rows]
                            .sort((a, b) => b.value - a.value)
                            .slice(0, 15)
                            .map((r) => ({ label: r.group, value: r.value }))}
                        />
                        {currentDetails.truncated && (
                          <p className="text-xs text-fg-muted">Partial results — analysis limits reached.</p>
                        )}
                      </>
                    ) : (
                      <p className="text-sm text-fg-muted">
                        {dimension
                          ? "Loading breakdown…"
                          : keys.length
                            ? "Choose an automatically discovered event property."
                            : currentDetails
                              ? "No properties discovered."
                              : discover
                                ? "Discovering properties…"
                                : "Discover properties when needed."}
                      </p>
                    )}
                  </div>
                </Section>
              )}
              {w === "events" && widgets.includes("events") && (
                <Section title="Top events">
                  <div className="space-y-3 p-4">
                    <ControlInput
                      aria-label="Search ranked events"
                      placeholder="Filter events…"
                      value={eventSearch}
                      onChange={(e) => {
                        setEventSearch(e.target.value);
                        setEventLimit(10);
                      }}
                      className="w-full rounded border border-border bg-surface-2 px-2 py-1.5 text-xs"
                    />
                    <ControlSelect
                      searchable
                      aria-label="Sort events"
                      value={
                        compare && !ready?.warning ? eventSort : eventSort === "name" ? "name" : "volume"
                      }
                      onChange={(e) => setEventSort(e.target.value)}
                      className="w-full rounded border border-border bg-surface-2 p-1.5 text-xs"
                    >
                      <option value="volume">Highest activity</option>
                      <option value="name">Event name</option>
                      {compare && !ready?.warning && (
                        <>
                          <option value="growth">Largest increase</option>
                          <option value="decline">Largest decrease</option>
                        </>
                      )}
                    </ControlSelect>
                    {rankedEvents.slice(0, eventLimit).map((r) => (
                      <button
                        key={r.value}
                        onClick={() => {
                          setEvent(r.value);
                          setDimension("");
                          setBucketFocus(null);
                        }}
                        className="block w-full text-left"
                      >
                        <div className="flex justify-between gap-2 text-sm">
                          <span className="truncate">{r.value}</span>
                          <span className="shrink-0 tabular-nums">
                            {r.count.toLocaleString()}
                            {compare && !ready?.warning && (
                              <span className="ml-2 text-xs text-fg-muted">
                                {r.count - (priorByEvent.get(r.value) ?? 0) > 0 ? "+" : ""}
                                {(r.count - (priorByEvent.get(r.value) ?? 0)).toLocaleString()}
                              </span>
                            )}
                          </span>
                        </div>
                        <div className="mt-1 h-2 rounded bg-surface-2">
                          <div
                            className="h-2 rounded bg-accent"
                            style={{ width: Math.min(100, total ? (r.count / total) * 100 : 0) + "%" }}
                          />
                        </div>
                      </button>
                    ))}
                    {rankedEvents.length === 0 && (
                      <p className="text-xs text-fg-muted">
                        {available ? "No matching events." : "Waiting for event data…"}
                      </p>
                    )}
                    {rankedEvents.length > eventLimit && (
                      <button onClick={() => setEventLimit((n) => n + 20)} className="text-xs text-accent">
                        Show more events
                      </button>
                    )}
                  </div>
                </Section>
              )}
              {w === "insights" && widgets.includes("insights") && (
                <Section title="Activity intelligence">
                  <div className="space-y-3 p-4 text-sm text-fg-muted">
                    {trackingDiagnostics.length > 0 && (
                      <div className="space-y-2">
                        <p className="text-xs font-semibold uppercase tracking-wide text-fg-muted">
                          Tracking quality
                        </p>
                        {trackingDiagnostics.map((d) => (
                          <div key={d.title + d.detail} className="rounded-lg border border-border p-3">
                            <p className="font-medium text-fg">{d.title}</p>
                            <p className="mt-1 text-xs">{d.detail}</p>
                            {d.action && (
                              <button
                                className="mt-2 text-xs text-accent"
                                onClick={() => {
                                  setEvent(d.action!);
                                  setDimension("");
                                  setBucketFocus(null);
                                }}
                              >
                                Inspect event
                              </button>
                            )}
                          </div>
                        ))}
                      </div>
                    )}
                    {available && (rows.length > 0 || movers.length > 0) ? (
                      <>
                        {rows.length > 0 && (
                          <p>
                            {rows[0].value} is the most frequent action in this report (
                            {((rows[0].count / Math.max(total, 1)) * 100).toFixed(1)}% of recorded actions).
                          </p>
                        )}
                        {compare && change !== null && (
                          <p>
                            Activity {change >= 0 ? "increased" : "decreased"} by{" "}
                            {Math.abs(change).toFixed(1)}% compared with the previous period.
                          </p>
                        )}
                        {anomaly && (
                          <div className="rounded-lg border border-border p-3">
                            <p className="font-medium text-fg">
                              Unusual activity {anomaly.z > 0 ? "spike" : "drop"}
                            </p>
                            <p className="text-xs">
                              {anomaly.last.label} UTC · {anomaly.last.value.toLocaleString()} events versus{" "}
                              {Math.round(anomaly.mean).toLocaleString()} average across{" "}
                              {anomaly.baselineCount} earlier buckets ({anomaly.method}).
                            </p>
                            <p className="text-xs">
                              Deviation score {anomaly.z.toFixed(1)}; exploratory signal; not a formal
                              significance test.
                            </p>
                          </div>
                        )}
                        {compare &&
                          movers.map((m) => (
                            <button
                              key={m.name}
                              onClick={() => {
                                setEvent(m.name);
                                setDimension("");
                              }}
                              className="block w-full rounded-lg border border-border p-3 text-left hover:bg-surface-2"
                            >
                              <div className="flex items-center justify-between gap-2">
                                <span className="truncate font-medium text-fg">{m.name}</span>
                                <span
                                  className={
                                    "font-semibold tabular-nums " +
                                    (m.delta > 0 ? "text-emerald-500" : "text-amber-500")
                                  }
                                >
                                  {m.delta > 0 ? "+" : ""}
                                  {m.delta.toLocaleString()}
                                </span>
                              </div>
                              <p className="mt-1 text-xs">
                                {m.before.toLocaleString()} → {m.now.toLocaleString()} events ·{" "}
                                {m.before
                                  ? ((m.delta / m.before) * 100).toFixed(1) + "% change"
                                  : "new activity"}
                              </p>
                            </button>
                          ))}
                        {identity &&
                          identity.matched > 0 &&
                          identity.identified_events / identity.matched < 0.5 && (
                            <p className="rounded border border-border p-2 text-xs">
                              Identity coverage is below 50%. Review user identification before interpreting
                              audience metrics.
                            </p>
                          )}
                        {compare && !ready?.warning && !movers.length && (
                          <p className="text-xs">
                            No event changes meet the minimum volume and absolute-change thresholds.
                          </p>
                        )}
                        <p className="text-xs">
                          Ranked by absolute event-count change; not a statistical anomaly test.
                        </p>
                      </>
                    ) : (
                      <p>Insights appear when matching data is available.</p>
                    )}
                  </div>
                </Section>
              )}
              {w === "journey" && widgets.includes("journey") && (
                <div className="grid gap-4 lg:grid-cols-2">
                  <Section title="Suggested conversion funnel">
                    <div className="space-y-2 p-4">
                      {currentJourney?.funnel.map((step, i) => (
                        <div key={i} className="text-sm">
                          <div className="flex justify-between gap-2">
                            <span>
                              {i + 1}. {step.event_name}
                            </span>
                            <span>{step.sessions.toLocaleString()} sessions</span>
                          </div>
                          <div className="mt-1 h-2 rounded bg-surface-2">
                            <div
                              className="h-2 rounded bg-accent"
                              style={{
                                width:
                                  Math.min(
                                    100,
                                    (step.sessions / Math.max(1, currentJourney.funnel[0].sessions)) * 100,
                                  ) + "%",
                              }}
                            />
                          </div>
                        </div>
                      ))}
                      {!currentJourney?.funnel.length && (
                        <p className="text-sm text-fg-muted">
                          {currentJourney
                            ? currentJourney.errors.includes("Funnel unavailable")
                              ? "Funnel unavailable."
                              : "Not enough events for a suggested funnel."
                            : "Loading funnel…"}
                        </p>
                      )}
                      <p className="text-xs text-fg-muted">
                        Suggested steps, not a configured business conversion. Uses the entire tenant and
                        global time range.
                      </p>
                      <Link href="/analytics/funnel" className="text-sm text-accent">
                        Configure funnel
                      </Link>
                    </div>
                  </Section>
                  <Section title="Returning sessions">
                    <div className="overflow-x-auto p-4">
                      {currentJourney?.retention.length ? (
                        <table className="w-full text-left text-xs">
                          <thead>
                            <tr>
                              <th className="p-2">Cohort</th>
                              <th>Size</th>
                              <th>Day 1</th>
                              <th>Day 7</th>
                            </tr>
                          </thead>
                          <tbody>
                            {currentJourney.retention.slice(-10).map((r) => (
                              <tr key={r.cohort_period} className="border-t border-border">
                                <td className="p-2">{r.cohort_period}</td>
                                <td>{r.cohort_size}</td>
                                <td>
                                  {r.retained_pct[1] == null ? "—" : r.retained_pct[1].toFixed(1) + "%"}
                                </td>
                                <td>
                                  {r.retained_pct[7] == null ? "—" : r.retained_pct[7].toFixed(1) + "%"}
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      ) : (
                        <p className="text-sm text-fg-muted">
                          {currentJourney
                            ? currentJourney.errors.includes("Retention unavailable")
                              ? "Retention unavailable."
                              : "No cohorts available."
                            : "Loading retention…"}
                        </p>
                      )}
                      <p className="mt-2 text-xs text-fg-muted">Entire tenant and global time range.</p>
                      <Link href="/analytics/retention" className="text-sm text-accent">
                        Full retention report
                      </Link>
                    </div>
                  </Section>
                </div>
              )}
            </section>
          ))}
        </div>
        {!scopeLoading && tenantId && to > 0 && (template === "Overview" || template === "Website") && (
          <TopPageViews tenantId={tenantId} from={from} to={to} revision={revision} />
        )}
      </div>
    </div>
  );
}
export default function AnalyticsPage() {
  return (
    <Suspense fallback={null}>
      <AnalyticsWorkspace />
    </Suspense>
  );
}
function AnalyticsWorkspace() {
  const { language } = useLanguage();
  const params = useSearchParams();
  const shared = parseSharedReport(new URLSearchParams(params.toString()));
  const [advanced, setAdvanced] = useState(() => params.has("events"));
  if (shared.kind !== "none")
    return (
      <SharedReportGate
        target={shared}
        renderReport={(query) => {
          try {
            if (!reportTemplates.some((t) => t.name === JSON.parse(query).template)) throw Error();
          } catch {
            return <p role="alert">{translate("Invalid saved report.", language)}</p>;
          }
          return (
            <GuidedAnalytics
              key={JSON.stringify([
                shared.kind === "report" ? shared.tenantId : "",
                shared.kind === "report" ? shared.reportId : "",
                query,
              ])}
              initialReport={query}
            />
          );
        }}
      />
    );
  return advanced ? (
    <div className="space-y-3">
      <Button variant="ghost" onClick={() => setAdvanced(false)}>
        {translate("Back to reports", language)}
      </Button>
      <AdvancedAnalytics />
    </div>
  ) : (
    <GuidedAnalytics onAdvanced={() => setAdvanced(true)} />
  );
}
