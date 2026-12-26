"use client";
import { useConfirm } from "@/components/useConfirm";

import { ControlInput, Notice, PageTitle } from "@/components/DesignSystem";
import { SmartSelect as ControlSelect } from "@/components/SmartSelect";
import { useCallback, useEffect, useMemo, useState } from "react";
import dynamic from "next/dynamic";
import { useTenant } from "@/components/TenantContext";
import { useTimeRange, formatTimeRange } from "@/components/TimeRangeContext";
import { translate, useLanguage } from "@/components/LanguageContext";
import { Button } from "@/components/Button";
import { DashboardEvents } from "@/components/DashboardEvents";
import { PinnedFunnelCard } from "@/components/PinnedFunnelCard";
import { CustomDashboardWidget } from "@/components/CustomDashboardWidget";
import { DashboardWidgetFrame } from "@/components/DashboardWidgetFrame";
import {
  api,
  ApiError,
  type DashboardCache,
  type DashboardLayouts,
  type DashboardLayout,
  type DashboardWidget,
  type WidgetType,
} from "@/lib/api";
import {
  defaultCustomConfig,
  defaultDashboard,
  makeId,
  moveWidget,
  moveWidgetTo,
  WIDGETS,
} from "@/lib/dashboard-layout";
import { previousPeriod } from "@/lib/funnel";

const LineTrend = dynamic(
  () => import("@/components/Chart").then((m) => m.LineTrend),
  { ssr: false },
);
export default function Dashboard() {
  const { confirm, confirmation } = useConfirm();
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const { tenantId, tenants, loading: scopeLoading } = useTenant();
  const { from, to, hours } = useTimeRange();
  const [layouts, setLayouts] = useState<DashboardLayouts>(() => ({
    revision: 0,
    dashboards: [defaultDashboard()],
  }));
  const [selected, setSelected] = useState("overview");
  const [ready, setReady] = useState(false);
  const [layoutError, setLayoutError] = useState("");
  const [draft, setDraft] = useState<DashboardLayout | null>(null);
  const [creating, setCreating] = useState(false);
  const [newName, setNewName] = useState("");
  const [catalog, setCatalog] = useState(false);
  const [saving, setSaving] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [snapshot, setSnapshot] = useState<{
    key: string;
    data: DashboardCache;
    prior?: DashboardCache | null;
  }>();
  const [dataError, setDataError] = useState("");
  const [loading, setLoading] = useState(false);

  const reloadLayouts = useCallback(async () => {
    setReady(false);
    setLayoutError("");
    try {
      const result = await api.dashboardLayouts.get();
      const boards = result.dashboards.length
        ? result.dashboards
        : [defaultDashboard()];
      setLayouts({ ...result, dashboards: boards });
      const requested = new URLSearchParams(window.location.search).get(
        "dashboard",
      );
      setSelected(
        (id) =>
          boards.find((b) => b.id === requested)?.id ??
          (boards.some((b) => b.id === id) ? id : boards[0].id),
      );
      setReady(true);
    } catch {
      setLayoutError("Could not load dashboards.");
    }
  }, []);
  useEffect(() => {
    void reloadLayouts();
  }, [reloadLayouts]);

  useEffect(() => {
    if (!ready) return;
    const url = new URL(window.location.href);
    url.searchParams.set("dashboard", selected);
    window.history.replaceState(window.history.state, "", url);
  }, [ready, selected]);

  const board =
    layouts.dashboards.find((b) => b.id === selected) ?? layouts.dashboards[0];
  const visible = draft ?? board;
  const needsCache = visible.widgets.some(
    (w) =>
      w.type !== "top_events" && w.type !== "funnel" && w.type !== "custom",
  );
  const needsPrior = visible.widgets.some((w) =>
    ["events", "sessions", "users"].includes(w.type),
  );
  const key = JSON.stringify([tenantId, from, to, refresh]);
  const current = snapshot?.key === key ? snapshot : undefined;
  useEffect(() => {
    if (
      (!ready && !layoutError) ||
      scopeLoading ||
      !from ||
      !to ||
      !needsCache
    ) {
      setLoading(false);
      return;
    }
    let active = true;
    setLoading(true);
    setDataError("");
    let prior: DashboardCache | null | undefined;
    const range = { tenant_id: tenantId, from_ts: from, to_ts: to };
    // Render current data as soon as it arrives, even if comparison data is slow.
    api
      .dashboardCache(range)
      .then(
        (data) => {
          if (active) setSnapshot({ key, data, prior });
        },
        () => {
          if (active) setDataError("Could not load dashboard metrics.");
        },
      )
      .finally(() => {
        if (active) setLoading(false);
      });
    if (needsPrior)
      api
        .dashboardCache({
          tenant_id: tenantId,
          ...previousPeriod(from, to),
          summary: true,
        })
        .then((value) => {
          prior = value;
          if (active)
            setSnapshot((s) => (s?.key === key ? { ...s, prior } : s));
        })
        .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [
    ready,
    layoutError,
    scopeLoading,
    from,
    to,
    tenantId,
    key,
    needsCache,
    needsPrior,
  ]);

  async function persist(boards: DashboardLayout[], selection: string) {
    setSaving(true);
    setLayoutError("");
    try {
      const result = await api.dashboardLayouts.save({
        revision: layouts.revision,
        dashboards: boards,
      });
      setLayouts(result);
      setSelected(selection);
      setDraft(null);
      setCreating(false);
      setCatalog(false);
      setNewName("");
      return true;
    } catch (error) {
      setLayoutError(
        error instanceof ApiError && error.status === 409
          ? "Another admin changed the dashboards. Reload before saving."
          : "Could not save dashboards.",
      );
      return false;
    } finally {
      setSaving(false);
    }
  }
  function updateWidget(id: string, patch: Partial<DashboardWidget>) {
    setDraft(
      (d) =>
        d && {
          ...d,
          widgets: d.widgets.map((w) => (w.id === id ? { ...w, ...patch } : w)),
        },
    );
  }
  function addWidget(type: WidgetType) {
    setDraft(
      (d) =>
        d && {
          ...d,
          widgets: [
            ...d.widgets,
            {
              id: makeId(),
              type,
              size: WIDGETS[type].size,
              ...(type === "custom" ? { config: defaultCustomConfig() } : {}),
            },
          ],
        },
    );
    setCatalog(false);
  }
  function saveDraft() {
    if (!draft?.name.trim()) return;
    const clean = {
      ...draft,
      name: draft.name.trim(),
      widgets: draft.widgets.map((w) => ({
        ...w,
        title: w.title?.trim() || undefined,
      })),
    };
    void persist(
      layouts.dashboards.map((b) => (b.id === clean.id ? clean : b)),
      clean.id,
    );
  }
  function createBoard() {
    const name = newName.trim();
    if (!name || layouts.dashboards.length >= 20) return;
    const next = { id: makeId(), name, widgets: [] };
    void persist([...layouts.dashboards, next], next.id);
  }
  function duplicateBoard() {
    const next = {
      ...board,
      id: makeId(),
      name: (board.name.slice(0, 73) + " (copy)").slice(0, 80),
    };
    void persist([...layouts.dashboards, next], next.id);
  }
  async function deleteBoard() {
    if (
      layouts.dashboards.length < 2 ||
      !await confirm({ title: "Delete this dashboard?", description: board.name, confirmLabel: "Delete", danger: true })
    )
      return;
    const remaining = layouts.dashboards.filter((b) => b.id !== board.id);
    void persist(remaining, remaining[0].id);
  }
  const format = (n: number) => n.toLocaleString(language);
  const change = (type: WidgetType) => {
    if (!current?.prior || !["events", "sessions", "users"].includes(type))
      return "";
    const field = type as "events" | "sessions" | "users";
    const value = current.data[field],
      prior = current.prior[field];
    if (value == null || !prior) return "";
    return new Intl.NumberFormat(language, {
      style: "percent",
      signDisplay: "exceptZero",
      maximumFractionDigits: 1,
    }).format((value - prior) / prior);
  };
  const tenantLabel = tenantId
    ? tenants.find((x) => x.ID === tenantId)?.Name || tenantId
    : t("All tenants");
  const average = useMemo(
    () =>
      current?.data.events_by_hour?.length
        ? current.data.events_by_hour.reduce((sum, p) => sum + p.value, 0) /
          current.data.events_by_hour.length
        : 0,
    [current],
  );
  function download() {
    if (!current) return;
    const rows = [
      ["Metric", "Value"],
      ["Events", current.data.events],
      ["Sessions", current.data.sessions],
      ["Users", current.data.users ?? current.data.sessions],
      ["Online sessions", current.data.online_users ?? 0],
      [
        "Retention",
        current.data.retention_rate == null
          ? ""
          : `${(current.data.retention_rate * 100).toFixed(1)}%`,
      ],
      ["Tenants", current.data.tenants],
      ["Events per hour", Math.round(average)],
    ];
    const csv = rows
      .map((row) =>
        row.map((v) => `"${String(v).replaceAll('"', '""')}"`).join(","),
      )
      .join("\n");
    const url = URL.createObjectURL(
      new Blob([csv], { type: "text/csv;charset=utf-8" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = "eye-dashboard.csv";
    a.click();
    URL.revokeObjectURL(url);
  }
  function widgetContent(w: DashboardWidget) {
    if (w.type === "custom") {
      const config = w.config ?? defaultCustomConfig();
      return (
        <CustomDashboardWidget
          config={config}
          editing={!!draft}
          tenant={tenantId}
          from={from}
          to={to}
          refresh={refresh}
          onChange={(patch) =>
            updateWidget(w.id, { config: { ...config, ...patch } })
          }
        />
      );
    }
    if (w.type === "top_events")
      return scopeLoading || !from || !to ? null : (
        <DashboardEvents
          key={`${tenantId}-${from}-${to}-${refresh}`}
          tenantId={tenantId}
          from={from}
          to={to}
          embedded
        />
      );
    if (w.type === "funnel")
      return scopeLoading || !from || !to ? null : !tenantId ? (
        <p className="p-4 text-sm text-fg-muted">
          {t("Select a tenant to view its pinned funnel.")}
        </p>
      ) : (
        <PinnedFunnelCard
          key={`${tenantId}-${refresh}`}
          tenantId={tenantId}
          from={from}
          to={to}
          embedded
        />
      );
    if (!current)
      return (
        <p className="p-4 text-sm text-fg-muted">
          {t(loading ? "Loading…" : "No data yet.")}
        </p>
      );
    const data = current.data;
    if (w.type === "trend")
      return (
        <div className="p-4">
          <LineTrend data={data.events_by_hour ?? []} legend={t("Events")} />
        </div>
      );
    if (w.type === "tenants") {
      const points = data.events_by_tenant ?? [];
      const max = Math.max(0, ...points.map((p) => p.value));
      return (
        <div className="p-4">
          {points.length ? (
            <ol className="space-y-3">
              {points.map((p, index) => (
                <li key={`${p.label}-${index}`}>
                  <div className="mb-1 flex justify-between gap-3 text-sm">
                    <bdi className="min-w-0 break-words text-fg">{p.label}</bdi>
                    <span className="shrink-0 tabular-nums text-fg-muted">
                      {format(p.value)}
                    </span>
                  </div>
                  <div
                    className="h-1.5 overflow-hidden rounded-full bg-surface-2"
                    aria-hidden="true"
                  >
                    <div
                      className="h-full rounded-full bg-accent"
                      style={{ width: `${max ? (p.value / max) * 100 : 0}%` }}
                    />
                  </div>
                </li>
              ))}
            </ol>
          ) : (
            <p className="text-sm text-fg-muted">{t("No data yet.")}</p>
          )}
        </div>
      );
    }
    if (w.type === "technical") {
      const cachedAt =
        data.cached_at < 100000000000 ? data.cached_at * 1000 : data.cached_at;
      return (
        <div className="grid grid-cols-2 gap-3 p-4 sm:grid-cols-4">
          {[
            ["Events / hour", format(Math.round(average))],
            [
              "Events / minute",
              (average / 60).toLocaleString(language, {
                maximumFractionDigits: 1,
              }),
            ],
            [
              "Events / second",
              (average / 3600).toLocaleString(language, {
                maximumFractionDigits: 2,
              }),
            ],
            [
              "Cache age",
              `${format(Math.max(0, Math.round((Date.now() - cachedAt) / 1000)))} s`,
            ],
          ].map(([label, value]) => (
            <div key={label} className="rounded-lg bg-surface-2 p-3">
              <p className="text-xs text-fg-muted">{t(label)}</p>
              <p className="mt-1 text-lg font-semibold tabular-nums text-fg">
                {value}
              </p>
            </div>
          ))}
        </div>
      );
    }
    const value =
      w.type === "events"
        ? data.events
        : w.type === "sessions"
          ? data.sessions
          : w.type === "users"
            ? (data.users ?? data.sessions)
            : w.type === "online"
              ? data.online_users
              : data.retention_rate;
    const delta = change(w.type);
    return (
      <div className="px-4 pb-4">
        <p className="text-3xl font-semibold tracking-tight tabular-nums text-fg">
          {value == null
            ? "—"
            : w.type === "retention"
              ? value.toLocaleString(language, {
                  style: "percent",
                  maximumFractionDigits: 1,
                })
              : format(value)}
        </p>
        {delta && (
          <p className="mt-1 text-xs text-fg-muted">
            <span className="font-medium text-accent">{delta}</span>
            {" · "}
            {t("vs previous period")}
          </p>
        )}
        {(w.type === "online" ||
          w.type === "retention" ||
          w.type === "users") && (
          <p className="mt-1 text-xs text-fg-muted">
            {t(WIDGETS[w.type].description)}
          </p>
        )}
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-[1600px] pb-8">
      {confirmation}
      <header className="border-b border-border pb-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <p className="mb-1 text-xs font-semibold uppercase tracking-widest text-accent">
              Eye · {t("Analytics")}
            </p>
            <PageTitle>{t("Dashboard")}</PageTitle>
            <p className="mt-1 text-sm text-fg-muted">
              {t("Monitor activity and explore your metrics.")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2 print:hidden">
            <Button
              variant="secondary"
              onClick={() => setRefresh((r) => r + 1)}
              loading={loading}
            >
              {t("Refresh")}
            </Button>
            <Button variant="secondary" onClick={download} disabled={!current}>
              {t("Download CSV")}
            </Button>
            <Button variant="ghost" onClick={() => window.print()}>
              {t("Print report")}
            </Button>
            <Button
              onClick={() => {
                setDraft({
                  ...board,
                  widgets: board.widgets.map((w) => ({ ...w })),
                });
                setCreating(false);
              }}
              disabled={!ready || !!draft || saving}
            >
              {t("Edit dashboard")}
            </Button>
          </div>
        </div>
        <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2 print:hidden">
            <label
              className="text-sm font-medium text-fg-muted"
              htmlFor="dashboard-select"
            >
              {t("Dashboard")}
            </label>
            <ControlSelect
              id="dashboard-select"
              className="rounded-lg border border-border bg-surface px-3 py-2 text-sm text-fg"
              value={board.id}
              disabled={!!draft || !ready || saving}
              onChange={(e) => {
                setSelected(e.target.value);
                setCreating(false);
              }}
            >
              {layouts.dashboards.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.id === "overview" && b.name === "Overview"
                    ? t("Overview")
                    : b.name}
                </option>
              ))}
            </ControlSelect>
            <Button
              variant="ghost"
              disabled={
                !ready || !!draft || saving || layouts.dashboards.length >= 20
              }
              onClick={() => setCreating(!creating)}
            >
              {t("New dashboard")}
            </Button>
            <Button
              variant="ghost"
              disabled={
                !ready || !!draft || saving || layouts.dashboards.length >= 20
              }
              onClick={duplicateBoard}
            >
              {t("Duplicate")}
            </Button>
            <Button
              variant="ghost"
              disabled={
                !ready || !!draft || saving || layouts.dashboards.length < 2
              }
              onClick={deleteBoard}
            >
              {t("Delete")}
            </Button>
          </div>
          <div className="flex flex-wrap gap-2 text-xs text-fg-muted">
            <span className="rounded-full border border-border bg-surface px-3 py-1.5">
              {t("Tenant scope")} ·{" "}
              <bdi className="font-medium text-fg">
                {scopeLoading ? "…" : tenantLabel}
              </bdi>
            </span>
            <span className="rounded-full border border-border bg-surface px-3 py-1.5">
              {formatTimeRange(hours, language)}
            </span>
          </div>
        </div>
        {creating && (
          <form
            className="mt-4 flex flex-wrap items-end gap-2 rounded-lg border border-border bg-surface p-3"
            onSubmit={(e) => {
              e.preventDefault();
              createBoard();
            }}
          >
            <label className="flex flex-col gap-1 text-sm text-fg">
              {t("Dashboard name")}
              <ControlInput
                autoFocus
                maxLength={80}
                required
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                className="rounded-md border border-border bg-surface px-3 py-2"
              />
            </label>
            <Button type="submit" disabled={!newName.trim() || saving}>
              {t("Create dashboard")}
            </Button>
            <Button
              type="button"
              variant="ghost"
              onClick={() => setCreating(false)}
            >
              {t("Cancel")}
            </Button>
          </form>
        )}
      </header>
      {layoutError && (
        <div
          role="alert"
          className="mt-4 flex flex-wrap items-center gap-3 rounded-lg border border-danger/30 p-3 text-sm text-danger"
        >
          {t(layoutError)}{" "}
          <Button
            variant="secondary"
            onClick={async () => {
              if (!draft || await confirm({ title: "Discard unsaved changes?", confirmLabel: "Discard", danger: true })) {
                setDraft(null);
                setCreating(false);
                void reloadLayouts();
              }
            }}
          >
            {t("Reload dashboards")}
          </Button>
        </div>
      )}
      {dataError && needsCache && <Notice tone="danger">{t(dataError)}</Notice>}
      {draft && (
        <section className="mt-5 rounded-xl border border-accent/40 bg-surface p-4 print:hidden">
          <div className="flex flex-wrap items-end justify-between gap-3">
            <label className="flex flex-col gap-1 text-sm font-medium text-fg">
              {t("Dashboard name")}
              <ControlInput
                value={draft.name}
                maxLength={80}
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                className="rounded-md border border-border bg-surface px-3 py-2"
              />
            </label>
            <div className="flex flex-wrap gap-2">
              <Button
                variant="secondary"
                disabled={draft.widgets.length >= 30}
                onClick={() => setCatalog(!catalog)}
              >
                {t("Add widget")}
              </Button>
              <Button
                variant="ghost"
                onClick={() => {
                  setDraft(null);
                  setCatalog(false);
                }}
              >
                {t("Cancel")}
              </Button>
              <Button
                disabled={
                  !draft.name.trim() ||
                  saving ||
                  draft.widgets.some(
                    (w) =>
                      (w.title?.length ?? 0) > 80 ||
                      (w.type === "custom" &&
                        !/^\s*SELECT\s/i.test(w.config?.sql ?? "")),
                  )
                }
                onClick={saveDraft}
              >
                {t("Save changes")}
              </Button>
            </div>
          </div>
          {catalog && (
            <div className="mt-4 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {(Object.keys(WIDGETS) as WidgetType[]).map((type) => (
                <button
                  key={type}
                  type="button"
                  aria-label={t(WIDGETS[type].label)}
                  disabled={draft.widgets.length >= 30}
                  onClick={() => addWidget(type)}
                  className="rounded-lg border border-border p-3 text-start hover:border-accent hover:bg-surface-2 disabled:opacity-40"
                >
                  <span className="block text-sm font-semibold text-fg">
                    {t(WIDGETS[type].label)}
                  </span>
                  <span className="mt-1 block text-xs text-fg-muted">
                    {t(WIDGETS[type].description)}
                  </span>
                </button>
              ))}
            </div>
          )}
        </section>
      )}
      {!ready && !layoutError && (
        <p role="status" className="mt-5 text-sm text-fg-muted">
          {t("Loading…")}
        </p>
      )}
      {(ready || !!layoutError) && !visible.widgets.length && (
        <div className="mt-6 rounded-xl border border-dashed border-border p-10 text-center">
          <p className="text-sm text-fg-muted">
            {t("This dashboard has no widgets yet.")}
          </p>
          {!draft && (
            <Button
              className="mt-3"
              onClick={() => {
                setDraft({ ...board });
                setCatalog(true);
              }}
              disabled={!ready}
            >
              {t("Add widget")}
            </Button>
          )}
        </div>
      )}
      {(ready || !!layoutError) && (
        <section
          aria-label={t("Activity overview")}
          className="mt-5 grid grid-cols-1 gap-4 md:grid-cols-12"
        >
          {visible.widgets.map((w, index) => {
            if (w.type === "funnel" && w.id === "funnel" && !tenantId && !draft)
              return null;
            return (
              <DashboardWidgetFrame
                key={w.id}
                widget={w}
                editing={!!draft}
                index={index}
                count={visible.widgets.length}
                onChange={(patch) => updateWidget(w.id, patch)}
                onDropWidget={(source, target) =>
                  setDraft(
                    (d) =>
                      d && {
                        ...d,
                        widgets: moveWidgetTo(d.widgets, source, target),
                      },
                  )
                }
                onMove={(offset) =>
                  setDraft(
                    (d) =>
                      d && {
                        ...d,
                        widgets: moveWidget(d.widgets, index, offset),
                      },
                  )
                }
                onDuplicate={() =>
                  setDraft((d) => {
                    if (!d || d.widgets.length >= 30) return d;
                    const copy = {
                      ...w,
                      id: makeId(),
                      config: w.config ? { ...w.config } : undefined,
                    };
                    const widgets = [...d.widgets];
                    widgets.splice(index + 1, 0, copy);
                    return { ...d, widgets };
                  })
                }
                onRemove={() =>
                  setDraft(
                    (d) =>
                      d && {
                        ...d,
                        widgets: d.widgets.filter((x) => x.id !== w.id),
                      },
                  )
                }
              >
                {widgetContent(w)}
              </DashboardWidgetFrame>
            );
          })}
        </section>
      )}
    </div>
  );
}
